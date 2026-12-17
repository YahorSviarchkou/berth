# Architecture

One process. The Svelte UI runs in the system WebView (WebKitGTK on Ubuntu; WebView2 only while developing on Windows) and talks to the Go core through Wails bindings (calls) and Wails events (pushes). Only the Go core talks to Docker and to the operating system.

```mermaid
flowchart LR
  UI["Svelte UI<br/>Containers, Details, Images, Volumes, Projects"]
  Core["Go core<br/>docker, events, stats, logs, compose, apps, scenarios, desktop"]
  Docker["Docker Engine<br/>Unix socket"]
  OS["OS<br/>folders, terminal, tray"]
  UI -- "bindings: calls" --> Core
  Core -- "events: pushes" --> UI
  Core -- "Docker SDK" --> Docker
  Docker -- "/events, stats, logs streams" --> Core
  Core -- "internal/desktop" --> OS
```

## Packages

| Package | Responsibility |
|---|---|
| `internal/docker` | Lists (containers, images, volumes, `system df`) and actions (start, stop, restart, remove, prune) |
| `internal/events` | One `/events` subscription for the whole app; merges events arriving within ~100 ms into one push; reconnects and resyncs once |
| `internal/stats` | Stats (`stream=false`) for running containers on the list, refreshed about every 5 s while the Containers screen is visible, at most 4 requests in flight; a stream for the open container only |
| `internal/logs` | Log stream with `follow`, demultiplexing stdout and stderr, a tail capped at `logs.MaxTail` lines, copy and export to a `.log` file read again from Docker |
| `internal/compose` | Project name, working dir and config files from container labels; Dockerfile path for images built by compose from the service's `build.context` and `build.dockerfile`; the `docker compose` CLI (`cli.go`) for scenarios: services with their `depends_on` and its conditions, `up`, `stop`; `ProjectFromFile` for Open… (`config` of a compose file); `spec.go` runs a Dockerfile app's spec from stdin (`up --build`, `up --no-build`, `build`, and `config --quiet` to check a linked env file before a run); the dependency graph (`graph.go`): layers in start order, cycles, and the `depends_on` labels as a fallback |
| `internal/apps` | Dockerfile apps: `ParseDockerfile` (escape directive, continuations, heredocs, stages with `FROM … AS`, `ARG`, `EXPOSE` with ranges, `/udp` and variables), the run settings (`App`), `Spec` (the one-service compose spec, every `$` escaped as `$$`), `Command` (the matching `docker build && docker run`; `BuildCommand` the `docker build` alone), the env file (`envfile.go`: `ParseEnv` with compose's dotenv rules for the form's preview, secrets marked by `docker.IsSecretEnv`, a bounded read of regular files; `SuggestEnvFile`, the nearest `.env` from the Dockerfile's folder up to the folder with `.git`, never in home or the filesystem root), `FindDockerfiles` (`scan.go`: the context and two levels of subfolders, no hidden or dependency folders, no links, at most 5000 entries read and 200 results; the app's own Dockerfile always listed, marked when outside the context), the draft for a new Dockerfile and port warnings (published by another container, or a 300 ms TCP dial to `127.0.0.1` or `::1` answers, at most 8 in parallel, the app's own ports left out; never a listen). Ports go to `127.0.0.1` unless `PublishAll` |
| `internal/scenarios` | The store `<UserConfigDir>/berth/scenarios.json` (version 3: `scenarios`, `apps`; version 1 and 2 files are read and written back as 3 on the next change; version 2's `envFile: true`, the `.env` next to the Dockerfile, is read as `envFilePath`, the path. The key is new because Berth 0.2.1 decodes the whole file before its version check: with a string under its flag `envFile` it would call the file damaged, and with the new key it refuses it as newer; a `projects` list from early version 2 files is ignored and dropped on the next write, since a project opened with Open… is kept only by its scenarios), and the runner: one run per project, output batched per ~100 ms, exclusive mode first stops the rest of the project, then brings the scenario up; `RunApp` runs app actions under the same per-project lock. The `Launcher` (`launcher.go`) is what the Projects screen does: `Folders` (`folders.go`) and `DeleteScenarios` for its folder view and Delete all scenarios…, `OpenPath`, `SaveApp` (nothing while a run of the app goes, which the Runner tracks by app ID as well as name; no rename while the old name has containers, networks, named volumes or the image; a linked env file checked by compose), `CheckPorts`, `Dockerfiles` for the form's Dockerfile select, Build & Run, Rebuild & restart, Build only (`app-build`) and Run (`app-run`, `up --no-build --force-recreate`, refused with `ErrNotBuilt` when the labelled image is gone) through compose, each checking the env file first, `AppImage` (the labelled image's ID; `Outdated` when an app container runs another image ID, Restart to use the new image; `SettingsChanged` when its `berth.app.settings` label, a hash of the spec, differs from the saved settings', Restart to apply the new settings), Start, Stop and Remove through the Docker API (`AppResources` lists what the dialog shows, `RemoveApp` checks every item belongs to the app, then removes as `RemoveProject` does, then the labelled image, then forgets the app; removing the image without forgetting clears `builtAt`, so the app offers Build & Run again); `MarkBuilt` records a build (Build only too) only when the stored settings still match it |
| `internal/desktop` | Linux only: open a folder, open a terminal with `docker exec`, desktop notifications, the Downloads folder; a stub elsewhere so development builds run (`Notify` returns `ErrUnsupported`, so Windows runs write no toast registry keys) |
| `internal/update` | The update check: the newest release on GitHub against the running version, at most one request a day, the answer and the dismissed version in `<user config dir>/berth/update.json`. Which releases count: never drafts; GitHub's `prerelease` flag is ignored, since every release so far is a preview with a plain `X.Y.Z` tag; a semver pre-release tag (`1.1.0-rc.1`) only when the running version is a pre-release itself; tags longer than 64 characters or with identifiers outside `[0-9A-Za-z-]` never |

## Events

Pushes from Go to the frontend; `main.go` registers their payload types.

| Event | Payload | When |
|---|---|---|
| `docker:changed` | `events.Change` | Lists to reload, batched per ~100 ms; a container `create` or `destroy` also sets `volumes` |
| `docker:state` | `DockerState` | The `/events` stream connected or broke |
| `stats:list` | `[]stats.Sample` | A round of the list stats refresh |
| `stats:container` | `stats.Sample` | A sample of the open container |
| `logs:lines` | `LogBatch` | New log lines; `gen` is the generation `FollowLogs` returned, so batches of a replaced stream are dropped |
| `stream:error` | `StreamError` | A logs or stats stream ended on an error after its binding returned (not when it was stopped); `gen` names the logs stream |
| `stream:ended` | `StreamEnded` | A logs stream reached the end of the log, as when the container stops (not when it was stopped); the logs tab follows again once the container runs |
| `app:visibility` | `bool` | The window was shown (`true`) or hidden or minimised (`false`) |
| `update:available` | `update.Notice` | The update check found a newer release, once per version per session; `UpdateNotice()` returns the same for a UI that loads later, and `dismissed` says the toast was dismissed for that version |
| `scenario:output` | `scenarios.Output` | New lines of a scenario run's `docker compose` output, batched per ~100 ms or 200 lines; `runId` is what `RunScenario`, `StopScenario` or `UpAll` returned, and may arrive before the call returns |
| `scenario:done` | `scenarios.Done` | A scenario run ended; `error` is empty on success, `cancelled` after `CancelScenarioRun` or shutdown |
| `files:dropped` | `[]string` | Files dropped onto the window (Wails file drop on the element with `data-file-drop-target`); the frontend opens the first as with Open… |

## Dependency graph

Dependencies in a compose group's ⋯ menu opens a dialog mounted in `App.svelte` (store `depgraph.svelte.ts`), so it stays open while the group leaves and comes back in a `down` and `up`. `ProjectGraph` is called once per opening: it runs `docker compose config` and `compose.BuildGraph` lays the services out (layer = 1 + the highest layer of what a service depends on; the services of a cycle share one layer and `Warning` names the cycle; an edge that skips layers gets a waypoint slot in each layer it crosses, `GraphEdge.Via`, ordered with the nodes to cut crossings). `compose.ProjectGraph` holds the fallback: when `config` fails, the graph comes from the `com.docker.compose.depends_on` labels of the project's containers, `compose run` ones left out (`Source` `labels`, `Reason` says why); the dialog reads it again when a service gains or loses its container. A compose graph is read again once when a container shows up for a service it does not know, and on Reload. Container state is not in the graph: the dialog joins it from the containers list by `com.docker.compose.service`, and that list reloads on `docker:changed`, which every container event but `exec_*` sends, `health_status` included. No polling and no stream of its own. Zoom and pan are one CSS transform on the plane that holds the nodes and the SVG edges.

## Volumes

`Volumes()` returns the volume list and its users at once, with sizes unknown (`-1`). The Volumes screen then calls `VolumeSizes()`, which runs the slow `system df`, and fills sizes and totals when it returns. Only that screen calls it.

## Lifecycle

- Start: connect to Docker, read the lists once, subscribe to `/events`.
- Five seconds after start, and five seconds after the window is shown again: the update check, one at a time. Berth's only network call: `GET` of `api.github.com/repos/YahorSviarchkou/berth/releases?per_page=10` with a 5 s timeout, at most once a day, answered from `update.json` in between. The attempt is written to `update.json` before the request, and the request is skipped when that write fails. Any HTTP answer, an error status included, counts as the day's request, so a rate limit is not retried on every start; with no answer at all (offline, DNS, timeout) the previous `lastCheck` is put back. Skipped for `dev` builds and when `BERTH_NO_UPDATE_CHECK` is set to anything but `0`. Failures are logged at debug level only. It is a one-shot delay, not a polling timer.
- Screen shown: open its streams (and, for Containers, the list stats refresh). Screen left: cancel their contexts.
- Window minimized: cancel every stream and the stats refresh, keep `/events`, and refuse new streams until the window is restored. Restored: resync once.
- Window closed: hide to the tray, cancel every stream and the stats refresh but `/events`, keep the tray tooltip current. First close shows a one-time notification through `desktop.Notify` (Linux only).
- Tray "Open Berth": show the window, resync once. Tray "Quit Berth": cancel everything and exit.
- Scenario run: lives only while its `docker compose` commands run, whatever the window does; its batching ticker stops with it. Shutdown cancels running commands (interrupt, then kill after 10 s) and waits up to 12 s, past that grace. `ScenarioRuns` lists the runs that are going, so a reloaded window picks them up.

## Scenarios and the compose CLI

Scenarios are the one place Berth runs `docker compose` instead of the SDK: creating a project's containers from nothing (build, pull, networks, `depends_on`) would mean re-implementing compose. The CLI gets `DOCKER_HOST` set to the endpoint of Berth's own client, so it reaches the Engine the footer shows. A scenario keeps the project's name, folder and compose files, so it runs after `down`, when no container carries the labels. Missing `docker` or the compose plugin gives `docker compose not found: install docker-compose-plugin`.

The Projects screen groups by Type (compose projects, then apps) or by Folder: `ProjectFolders` passes the items' folders (a compose project's working dir or first file's folder, an app's build context) to `Launcher.Folders`, which walks each up to the nearest `.git`, a folder or a file, at most 10 levels, never taking home or the filesystem root, and caches the answer per folder for the session. The repository is that folder and the top group its parent; without `.git` the item's parent and grandparent stand in, and an item without a folder goes to Other. Delete all scenarios… sends `DeleteScenarios(project, ids)`, the IDs the dialog listed; the store removes them in one write, or none when one is gone or belongs elsewhere, and the launcher refuses while a run of the project goes.

Open… and a dropped file go through `OpenPath`: a Dockerfile by name (`Dockerfile`, `*.Dockerfile`, `Dockerfile.*`) opens the run form; anything else is tried as a compose file with `docker compose config`, whose `name` becomes the project; the frontend opens New scenario… with it, and only a saved scenario keeps it (the Projects screen lists compose projects with scenarios; Up all for the rest is on Containers); failing that, a file whose first instruction after any `ARG` is `FROM` is taken as a Dockerfile.

A Dockerfile app is a one-service compose project (service `app`, image `<name>-app`, container `<name>-app-1`, label `berth.app=<id>` on the image and the container). Berth writes its spec to `docker compose --file=-` on stdin and never writes into the user's folder; the context is the project directory. Its group on Containers and its row on Projects route every action by `berth.app`, so nothing reads `config_files`, which compose sets to `-`. Only builds need the build folder: start, stop and remove find the app's containers by `berth.app` and its project label, so they work once the folder moved and never touch another project of the same name. A build records `builtAt`; Rebuild & restart is marked when the Dockerfile is newer, checked when the menu or the Projects screen opens. An app with `builtAt` and no container shows "Built … · not running" on Projects with Run, which starts the image without building. Build image in the ⋯ menu builds while the container keeps running; opening the menu asks `AppImage`, and while the container runs an older image ID the menu offers Restart to use the new image (`app-run`). The env file is linked by its path (`env_file`), never copied into `scenarios.json`: compose reads it at every compose run, and `environment` from the rows wins over it. `apps.ParseEnv`, the form's preview, ports compose-go's dotenv parser (`dotenv/parser.go`); errors name the line, never a value, and `checkEnvFile` cuts compose's own message before the first quote, where compose repeats the line. Copy into rows leaves secret-marked variables in the file unless the user includes them, and `apps.Command` prints a secret-looking row as `-e NAME`. Errors the frontend acts on carry a code in the rejected call's `cause` (`errors.go`, the service's `MarshalError`): `env-file-missing`, `not-built`.

The runner allows one run per project, of any kind, apps included: a scenario's Up (with Stop the other services it stops the rest of the project first, then brings the scenario up), its Stop, and Up all, which is a plain `docker compose up -d` (compose picks the services, so `COMPOSE_PROFILES` from the environment or the project's `.env` applies) and stops nothing. The frontend shows every run in the one run panel; a run whose panel is hidden shows as a footer chip and ends with a toast.
