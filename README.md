# Berth

A lightweight desktop GUI for the native Docker Engine on Ubuntu.

[![CI](https://github.com/YahorSviarchkou/berth/actions/workflows/ci.yml/badge.svg)](https://github.com/YahorSviarchkou/berth/actions/workflows/ci.yml) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Website: [yahorsviarchkou.github.io/berth](https://yahorsviarchkou.github.io/berth/) · Download: [Releases](https://github.com/YahorSviarchkou/berth/releases)

## Why Berth

On Linux the Docker Engine runs natively, so Docker Desktop and its VM are
not needed to run containers, only to look at them. Berth is the small window
for that everyday part: see your containers grouped by compose project,
start, stop, restart and remove them, read logs, environment and mounts, and
clean up images and volumes. It talks to the local Engine socket directly,
opens no network port, keeps nothing running in the background except one
Docker events stream, and lives in the tray when its window is closed.

Privacy: Berth collects nothing. Its only connection outside your machine
is the update check to `api.github.com`: once at startup, at most once a
day after that, and when you ask (see [Update](#update)).

Built with Go, [Wails v3](https://v3.wails.io), Svelte with TypeScript and
the official Docker Go SDK.

## Features

**Containers**

- Containers grouped by compose project, with standalone containers apart.
- Per project: running count, Stop all or Start all, open the project
  folder, copy the compose file path; Restart all, Up all, the project's
  scenarios and Remove… in its ⋯ menu.
- Hide stopped in a compose project's ⋯ menu folds its stopped containers
  into one row, "3 stopped · Show", and is remembered. Only the view
  changes: a search and the filters still find them, and the project's
  actions still include them.
- A Dockerfile app shows as a group with a `Dockerfile` badge and its
  Dockerfile path; its ⋯ menu has Rebuild & restart (marked when the
  Dockerfile or the build settings changed since the last build), Build image (the container
  keeps running; the menu then offers Restart to use the new image until
  it is recreated, or Restart to apply the new settings after run
  settings were saved without a run), Edit run settings… and Remove….
- Start, stop, restart and remove each container; Remove stopped for the list.
- A container that ended with an error shows its exit code in red, and one
  whose health check fails is marked "unhealthy" in amber; the project's
  header counts both. The codes an ordinary stop leaves (130, 137, 143)
  stay grey.
- Filter by state (all, running, stopped) and search by name, image or port.
- CPU and memory per container while the list is on screen. CPU is a
  percentage of one core next to the most the container can use: its own
  limit, or every core of the machine (`106% / 1600%` on 16 cores). CPU or
  memory at 90 % or more of its limit turns red, and the tooltip says how
  much of the limit is used. The status bar adds up all containers.
- Published ports as links.
- Updates live from Docker events: no polling.
- Dependencies in a project's ⋯ menu: its services in start order, which
  waits for which (started, healthy or completed, optional ones dashed),
  and each container's state as the project comes up. Zoom and pan for
  large projects.
- Logs in a project's ⋯ menu: the logs of all its services as one, in the
  order of time, each line with its service's name and colour. Show only
  some services, filter by text, and export what is chosen.

**Container details**

- Logs: follow, tail length, timestamps, text filter, copy, and Export .log
  to the Downloads folder, with a button that shows the file there.
- Environment: every variable, with secrets hidden until revealed.
- Mounts: bind mounts with Open folder, volumes and tmpfs.
- Shell & files: open `docker exec` in your terminal (sh, bash or ash), and a
  ready `docker cp` command to copy files out without root.
- Live CPU against its maximum, memory, network and block I/O while the
  container is open.

**Images**

- Repository, tag, size, created, and which containers use each image.
- The Dockerfile path for images built by compose or as a Dockerfile app,
  or labelled with their source, with Open build folder.
- Filter by in use or dangling; remove an image, or Remove dangling with the
  space it frees.
- The size of the build cache, and Clean cache, which deletes what nothing
  uses, as `docker builder prune` does; images stay. The cache of builders
  made with `docker buildx create` is not shown: clean it with
  `docker buildx prune --builder <name>`.

**Volumes**

- Driver, size, mountpoint (with Copy) and the containers that use each
  volume; filter by in use or unused.
- Remove a volume, Remove unused.

**Projects**

- Everything Berth can start, also while nothing of it runs: the compose
  projects you opened or made scenarios for, and the Dockerfile apps. Each
  has one primary action (Up all; Build & Run, Run, Start or Stop for an
  app) and a ⋯ menu. A project that is only on Docker is not listed: Open…
  or New scenario… adds it, and Up all for it is in its group's ⋯ menu on
  Containers.
- A project or an app whose folder, compose file or Dockerfile is gone is
  marked, and what needs those files is off until they are back.
- Group by Type lists compose projects, then Dockerfile apps. Group by
  Folder puts both, by name, under their repository (the nearest folder
  with `.git` above the project's folder or the app's build context) and
  the folder that holds it; outside a repository the item's parent folder
  stands in for it (never your home folder: a folder right under home
  stands alone), and a project whose folder Berth does not know goes to
  Other. Inside a repository the cards show their paths from it; the
  tooltip and Copy keep the full path. Folders collapse, and both the
  choice and the collapsed folders are remembered.
- Delete all scenarios… in a compose project's ⋯ menu deletes its
  scenarios after naming each one; the containers stay. A project opened
  with Open… stays listed, any other leaves the list. Remove from
  Projects… makes Berth forget an opened project, with its scenarios if it
  has any; the containers and the compose files stay.
- Open… (or a file dropped on the window) takes a compose file or a
  Dockerfile. A compose file adds its project, named as `docker compose
  config` names it, so Up all works before the project ever ran and
  without a scenario. Compose tells projects apart by name: opening
  another file of the same name asks whether it takes the project over.
- A Dockerfile opens the run form: name; the Dockerfile, picked from the
  ones in the build context and its subfolders or any other file (one
  outside the context is allowed and marked), and the build context
  itself; ports from `EXPOSE` (with a warning when a host port is taken;
  another Dockerfile offers its ports without replacing yours); under
  Advanced the env file, the environment, volumes, build args, the target
  stage, the restart policy and Publish on all interfaces. Show the command
  gives the matching `docker build … && docker run …`, or `docker build …`
  alone for Build only, to copy.
- The env file is linked, not copied: Berth keeps its path, and compose
  reads it again at every build and run (`env_file`, with compose's quotes
  and `${VAR}`). Without one, Berth suggests the nearest `.env` from the
  Dockerfile's folder up to the project root (the folder with `.git`),
  never applied unasked. The form previews its variables, secrets hidden
  as on the Environment tab, marks the ones a row overrides (rows win, as
  `environment` beats `env_file`), and Copy into rows copies them into
  rows, leaving secrets in the file unless Include secret values is
  ticked. A file that is gone stops the run with its path and leads to the
  run settings. Show the command prints a secret-looking row as
  `-e NAME`, and a build arg as `--build-arg NAME`, without its value.
- Ports are published on the IPv4 loopback (`127.0.0.1`) unless Publish
  on all interfaces is ticked: on Ubuntu Docker's own firewall rules
  bypass `ufw`, so a port on `0.0.0.0` is open to the network.
- Build & Run builds the image and starts the container as a one-service
  compose project: Berth passes the spec to `docker compose` on stdin and
  writes no file into your project. Build only builds the same image and
  creates no container; the app then shows "Built … · not running" and
  Run, which starts the image without building it again (`up --no-build`). The run settings live in
  `~/.config/berth/scenarios.json`. Start, Stop and Remove… go through the
  Docker API, so they work after the build folder moved; Remove… deletes
  exactly what it lists, and the image's name when ticked (`docker rmi
  <name>-app`, without force). An image another container uses stays, and
  the dialog says so first. Settings wait while a run of the app goes on,
  and an app is renamed only once its old name has no containers,
  networks, named volumes or image left.
- With Docker down the Projects screen still lists the scenarios and apps;
  runs and Open… wait for Docker.

**Scenarios**

- Save a subset of a compose project's services (say auth, postgres and
  redis out of twenty) and bring exactly those up with one click, even when
  the project is fully down: `docker compose up` builds, pulls and starts
  them with what they depend on.
- Services behind compose profiles are listed too; the editor marks the
  services that come up as dependencies.
- Without the option scenarios add up: Up leaves the other services as
  they are. With "Stop the other services", Up first stops the rest of the
  project, so variants that take the same port can be switched.
- Up all runs a plain `docker compose up -d` for the project (the services
  without a profile, plus the profiles `COMPOSE_PROFILES` enables), from the
  ⋯ menu or the Projects screen.
- Live output of the run with Cancel, in a panel under every screen: drag
  its top edge to resize it, or expand it to the whole window between the
  navigation and the status bar. Scenarios are personal: they live in
  `~/.config/berth/scenarios.json`, not in the project.

**Notifications**

- The bell in the header opens what happened, newest first: a build or a
  start from Berth is done, a run failed, a container failed or ran out of
  memory, a container became unhealthy, a compose project was started,
  stopped, restarted or removed outside Berth. The badge counts the
  problems that are new since you last looked; a dot means that only other
  things are.
- An entry leads to the container's logs, the project or the run's output.
- A log you exported has an entry with its path, which shows the file in its
  folder; it does not light the bell.
- Containers of one project that fail together are one entry, and a
  container that Docker restarts in a loop keeps one entry that counts
  ("failed 5 times"); one you start again yourself is reported anew.
- What you do to a compose project in a terminal is one quiet entry per
  project, its latest ("shop: 5 containers started"), also while Berth is
  in the tray. What you do in Berth itself gives none, nor does a
  standalone container you start or stop, or one that runs in your terminal
  (`--rm`, `-it`, `docker compose run`).
- While you look at another window, or Berth is in the tray, a run that
  ended and a problem also show as a desktop notification, with names and
  exit codes only; a click opens it in Berth. The switch is in the panel, on by default. The entries are
  kept only until Berth quits.

**Tray**

- Closing the window keeps Berth in the tray; the first close says so in a
  notification.
- The tray tooltip counts running and stopped containers; the menu has
  Check for updates…, Open Berth and Quit Berth.
- While the window is hidden, only the Docker events stream stays open.

Winter look, a seasonal extra of this version: a hat on the logo, and ice, a
sleigh, a small tree, a gift box and snow to play with in the header. It moves only when
Berth opens, a run ends well or you touch it; click the version in the status
bar to turn it off.

Destructive actions always ask first and say what will be deleted.

## Requirements

- Ubuntu 22.04 (GNOME) is the target; 24.04 works too. Berth uses
  WebKit2GTK 4.1 through Wails' GTK3 build.
- Docker Engine (`docker-ce`) running locally.
- Your user in the `docker` group: `sudo usermod -aG docker $USER`, then log
  out and back in.
- Runtime packages: `sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0`
  (present on a standard Ubuntu desktop).
- Optional: the `docker` CLI, used by Open in terminal, and with the compose
  plugin (`sudo apt install docker-compose-plugin`) by Projects: scenarios,
  Up all and Dockerfile apps.
- For the tray icon: the Ubuntu AppIndicators extension (enabled by default
  on Ubuntu).

## Install

Download a release from the
[Releases](https://github.com/YahorSviarchkou/berth/releases) page. Each
release has two packages, both for Ubuntu 22.04 on amd64 (24.04 works
too), and a
[Windows build for developers](#windows-for-developers):

| File | Installs |
|---|---|
| `berth-<version>-linux-amd64.tar.gz` | For your user, no sudo, with `install.sh` |
| `berth_<version>_amd64.deb` | System-wide, with apt |

Check the downloads against the release's `SHA256SUMS` with
`sha256sum -c --ignore-missing SHA256SUMS`. The newest full release is also
at
[releases/latest/download/berth-linux-amd64.tar.gz](https://github.com/YahorSviarchkou/berth/releases/latest/download/berth-linux-amd64.tar.gz).

### Tarball, no sudo

Berth installs into your home folder:

| File | Installed to |
|---|---|
| Binary | `~/.local/bin/berth` |
| Menu entry | `~/.local/share/applications/berth.desktop` |
| Icon | `~/.local/share/icons/hicolor/256x256/apps/berth.png` |

```sh
tar -xzf berth-<version>-linux-amd64.tar.gz
./berth-linux-amd64/install.sh
```

Start Berth from the app menu. The installer warns about missing runtime
packages, the `docker` group and the `docker` CLI; it installs either way.

To remove it: `./berth-linux-amd64/uninstall.sh`.

A CI build works the same way: the Artifacts of a
[CI run](https://github.com/YahorSviarchkou/berth/actions/workflows/ci.yml)
have `berth-linux-amd64.tar.gz` (needs a GitHub login;
`gh run download -n berth-linux-amd64.tar.gz` works too).

### .deb, system-wide

```sh
sudo apt install ./berth_<version>_amd64.deb
```

It installs to `/usr/local/bin` and pulls in `libgtk-3-0` and
`libwebkit2gtk-4.1-0`. To remove it: `sudo apt remove berth`.

### Update

Berth shows its version in the status bar and the tray menu, and
`berth --version` prints it. A few seconds after every start, Berth asks
GitHub's releases API whether a newer release exists, without sending
anything about you or your containers; kept open in the tray, it asks again
when you open the window and a day has passed. When a newer release exists,
the status bar shows `Update: <version>` and a notice offers How to update
(Dismiss hides the notice for that version; the status bar chip stays).

To check at any time, click the version in the status bar, or choose
Check for updates… in the tray menu: the popover shows when Berth last
checked and Check for updates, which answers with the latest version or the
newer release, also one whose notice you dismissed. Set
`BERTH_NO_UPDATE_CHECK=1` in Berth's environment to turn every check off;
the popover then says so.

To update, install the newer release the same way as the old one; it
replaces the installed version:

- Tarball: unpack the new tarball and run `./berth-linux-amd64/install.sh`
  again. This is safe while Berth runs; then choose Quit Berth in the tray
  menu and start it again.
- .deb: `sudo apt install ./berth_<version>_amd64.deb`, then restart Berth
  the same way.

Moving from the tarball to the .deb, run `uninstall.sh` first, or the copy
in `~/.local` keeps starting instead of the system one.

### Windows (for developers)

Each release also has `berth-<version>-windows-amd64-developer.zip`, for
developers who want to look at the interface on Windows 10 or 11 with Docker
Desktop running. Unzip it and start `berth.exe`; to update, replace it with
the newer one. It is the development build, not a supported platform:

- Berth is made to replace Docker Desktop on Ubuntu. On Windows it is only
  another window onto Docker Desktop's engine.
- Linux-only features say so instead of working: Open folder, Open in
  terminal, desktop notifications. Root filesystem paths are inside Docker
  Desktop's VM.
- Cancel of a scenario may not stop a `docker compose up` that has started.
- `berth.exe` is not signed, so Windows SmartScreen may warn before the
  first start (More info, then Run anyway).
- Scenarios need Docker Desktop's `docker` CLI on the `PATH` (it is there by
  default).

Reports from Windows are welcome; Ubuntu comes first.

### From source

Install the build dependencies, Go (the version in `go.mod`, from
[go.dev](https://go.dev/dl/)), Node.js 24 and the Wails CLI:

```sh
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
```

Then, in the repository:

```sh
wails3 task build       # production build in bin/berth
wails3 task install     # build and install into ~/.local, as above
wails3 task uninstall
```

`wails3 task linux:tarball` builds the same tarball as CI, and
`wails3 task linux:package` an optional `.deb` that installs system-wide.

## Development

Development happens on Windows with Docker Desktop; Windows gets no
features of its own (releases carry it only as a zip for developers). Linux-only behaviour
(folders, terminal, tray details) is checked on Ubuntu.

```sh
wails3 task dev                 # hot reload
wails3 task check               # go vet, go test, frontend checks
wails3 task test:integration    # tests against the local Docker
```

The `berth-dev` compose project in `testdata/compose` covers every screen:
a web server with a published port, a cache with a volume, a locally built
app with bind mounts and secrets in its environment, a logger, and a worker
behind the `tools` profile for scenarios.

```sh
wails3 task stand:up            # docker compose ... up -d --build
wails3 task stand:down          # removes it with its volumes
```

The manual test plan for Ubuntu is [docs/ubuntu-checklist.md](docs/ubuntu-checklist.md).

## Project layout

| Path | What |
|---|---|
| `main.go`, `app.go` | Wails entry point and the bindings the frontend calls |
| `internal/` | Docker SDK access, events, stats, logs, compose paths and CLI, Dockerfile apps, scenarios and known projects, desktop integration |
| `frontend/` | Svelte + TypeScript UI, one route per screen |
| `build/` | Wails build config; `build/linux` has the desktop entry, icon and `.deb` config |
| `scripts/` | `install.sh` and `uninstall.sh` for the user install; `screenshots/` takes the pictures below, through the Screenshots workflow |
| `testdata/compose/` | The `berth-dev` test stand |

[CLAUDE.md](CLAUDE.md) has the full map, commands and working agreements.

## Screenshots

| Containers | Container logs |
|---|---|
| ![Containers grouped by compose project and Dockerfile app, with CPU against its maximum, stopped containers folded, and a failed and an unhealthy container marked](docs/screenshots/containers.png) | ![Container details with CPU against its maximum, Logs tab](docs/screenshots/details-logs.png) |

| Project menu | Dependencies |
|---|---|
| ![A compose project's ⋯ menu with Hide stopped and its scenarios](docs/screenshots/group-menu.png) | ![The dependency graph of a compose project while it starts, one service waiting for health](docs/screenshots/dependencies.png) |

| Projects | Build & Run |
|---|---|
| ![Projects grouped by folder: compose projects with scenarios and Dockerfile apps](docs/screenshots/projects.png) | ![The run form of a Dockerfile with ports and an env file preview, secrets hidden](docs/screenshots/build-run.png) |

| Project logs | Notifications |
|---|---|
| ![The logs of all services of a compose project as one, each line with its service's name and colour](docs/screenshots/project-logs.png) | ![The notifications panel: exported logs with their path, an unhealthy and a failed container, projects started from a terminal, a Dockerfile app built and started, and the switch for desktop notifications](docs/screenshots/notifications.png) |

| Images | Volumes |
|---|---|
| ![Images with their registry or Dockerfile path, the containers that use them, a dangling one, and the button that cleans the build cache](docs/screenshots/images.png) | ![Volumes with sizes, mountpoints and the containers that use them](docs/screenshots/volumes.png) |

## License

MIT, see [LICENSE](LICENSE).
