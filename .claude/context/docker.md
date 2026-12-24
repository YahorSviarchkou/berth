# Docker API in Berth

What Berth reads from the Docker Engine API and how. Check the SDK docs before using anything not listed here.

## Endpoints

| Need | Endpoint (SDK) | Notes |
|---|---|---|
| Containers list | `GET /containers/json?all=1` (`ContainerList`) | Ports, state, status text, labels |
| One container | `GET /containers/{id}/json` (`ContainerInspect`) | Env, mounts, network; root filesystem path from `GraphDriver` or `Storage`, which depends on the image store (below). `internal/stats` reads the CPU limit from `HostConfig`: the smallest of `NanoCpus`, `CpuQuota` / `CpuPeriod` and the size of `CpusetCpus` |
| Actions | `start`, `stop`, `restart`, `DELETE /containers/{id}` | Remove of a running container needs `force`; ask the user |
| Stats | `GET /containers/{id}/stats` | `stream=false` returns after a second sample (about a second), so CPU % can use `precpu_stats`; do not use `one-shot`. The list refreshes running containers about every 5 s while the Containers screen is visible and the window is shown, with at most 4 containers in flight. The memory limit is in the answer (the machine's memory when the container has none), the CPU limit is not |
| Logs | `GET /containers/{id}/logs` | `follow`, `tail`, `timestamps`; non-TTY output is multiplexed with 8-byte headers (`stdcopy`). A follow request does not say where the history ends, so the merged project logs read it with a request of its own, then follow with `since` 10 ms before its last line and leave out what they had, by stream and timestamp |
| Events | `GET /events` | Filter `type=container,image,volume,builder`; the only builder event is `prune`; one subscription for the app. `docker update` sends a container `update` event. A container event's attributes hold its name and labels; `die` adds `exitCode` and `execDuration` (seconds it ran), `kill` adds `signal` (a number) |
| Images | `GET /images/json` | `identity=1` for the origin (Image store, below). With overlay2, empty `RepoDigests` usually means built locally (a local build that was pushed has a digest too). Dangling means untagged (`dangling=true`), whether or not a container uses it |
| Volumes | `GET /volumes` (`VolumeList`) | Fast; "Used by" comes from the mounts in the containers list |
| Volume sizes | `GET /system/df` (`DiskUsage`, volumes only) | Slow on large data: a separate call, only while the Volumes screen is open; a missing size is `-1` |
| Build cache size | `GET /system/df` (`DiskUsage`, build cache only) | A separate call, only while the Images screen is open; see Build cache below |
| Build cache clean-up | `POST /build/prune` (`BuildCachePrune`, never `All`) | Only on the user's confirmation; answers when all is deleted. Tests: only against a throwaway Engine (`BERTH_TEST_PRUNE_HOST`, `buildcache_integration_test.go`) |
| Prune | `POST /images/prune`, `POST /volumes/prune` | Image prune removes dangling images that no container uses; show what will go before calling |
| Networks | `GET /networks` (`NetworkList`), `DELETE /networks/{id}` | Only for removing a compose project: its networks by the project label, never `bridge`, `host`, `none` |

## Labels

| Label | Used for |
|---|---|
| `com.docker.compose.project` | Group containers by project; removing a project takes every network and named volume with this label, and every container of the project, orphans included. On a container it counts only together with `com.docker.compose.oneoff` or `com.docker.compose.hook` (`docker.ContainerProject`): `docker run` of an image compose built inherits the project and service labels from the image, and such a container is standalone |
| `com.docker.compose.project.working_dir` | Folder of the compose project |
| `com.docker.compose.project.config_files` | Compose files, comma-separated; `-` for a project run from a spec on stdin (Dockerfile apps), which Berth skips |
| `berth.app` | Set by Berth on a Dockerfile app's container and image: the app's ID in `scenarios.json`. The group's actions go by it, not by the compose files. A service of another project that runs the app's image inherits the label, so a group is the app's only when a container of service `app` with `config_files=-` has it (`containerApp` in `internal/compose`); compose sets both labels on every container, so neither is inherited |
| `berth.app.settings` | Set by Berth on a Dockerfile app's container: a hash of the compose spec it was created from. Differs from the saved settings' hash after Build only with new settings; absent on containers from before 0.2.2, which count as current |
| `berth.app.dockerfile` | Set by Berth on a Dockerfile app's image (`build.labels`, and `--label` in the docker build command it shows): the Dockerfile's absolute host path. The spec comes on stdin, so there is no compose file to read the path from; the Images screen takes it from here and counts the image as built locally, whether or not it carries compose's own labels, which depends on the compose version (5.6.0 sets them, the one on the CI runner does not). Images built before Berth set it show the path as unknown. Left out of the `berth.app.settings` hash, so containers stamped before it stay current |
| `com.docker.compose.service` | Service name; its `build.context` and `build.dockerfile` in the compose files give the Dockerfile path. Read from the image, or, when the compose version did not label the image it built, from the compose containers that run it; then the image counts as built by compose only when the service's Dockerfile path is found |
| `com.docker.compose.depends_on` | The service's `depends_on` when compose created the container, for the dependency graph when `config` fails (below) |
| `com.docker.compose.oneoff` | `False` on service containers, `True` on `docker compose run` ones, which stay in the project but not in the dependency graph; never on an image, network or volume. |
| `com.docker.compose.hook` | On the container of a `pre_start` hook (Compose 5), which stays only when the hook failed and has no `oneoff` and no path labels: it belongs to the project but, like `docker compose run`, does not speak for its service (`docker.IsReplica`) |
| `org.opencontainers.image.source` | Image source when set by the build. Ranks below both ways of finding a compose build, because an image inherits it from its base image |

## Image store

Docker Engine 29 uses the containerd image store by default on new installs; upgraded installs keep the `overlay2` graph driver. `docker info` shows which (`Storage Driver`, and `driver-type: io.containerd.snapshotter.v1` for containerd). With containerd, `system df` sizes can differ, and image sizes count the compressed content too (`alpine:3.20` is 12.2 MB there, 7.8 MB with overlay2).

Where an image came from (checked on 29.10.2 with containerd and 29.8.2 with overlay2):

- containerd: every tagged image has a repo digest, one built locally too, so digests prove nothing. `GET /images/json?identity=1&manifests=1` (API 1.54, Engine 29.3) gives each image manifest an `Identity`: `Build` for a BuildKit build, `Pull` for the repositories it was pulled from or pushed to, without the registry's port and whatever it was tagged since. It has neither for `docker commit` and the classic builder. The list costs the same with and without it (about 60 ms for 73 images). `docker.Image.Origin` holds it, and `compose.ImageSource` takes an image that was built here or never pulled as no registry image.
- overlay2: no manifests and no `Identity`, in the list or in inspect; a repo digest means pulled or pushed. Engines before API 1.54 with containerd give no origin in the list either, so local builds read as `registry` there.
- containerd drops an untagged image from the list when a rebuild takes its tag, even while a container runs it.

Root filesystem path (`docker.rootFS`, Files card):

- Graph driver: `GraphDriver.Data.MergedDir`, for running and stopped containers.
- containerd, API 1.52 and later: no `GraphDriver`; `Storage.RootFS.Snapshot.Name` names the snapshotter (`overlayfs`). Before 1.52 the daemon sends `GraphDriver` with that name and no `Data`. No field holds the path. The daemon mounts a running container's snapshot at `<DockerRootDir>/rootfs/<snapshotter>/<container ID>` and unmounts it on stop (moby `daemon/snapshotter/mount.go`, `mounter.target`, the same in 28.5 and 29.x); Berth derives that path for running containers only, with `DockerRootDir` from `Info`.
- Docker Desktop (`Info.OperatingSystem` is `Docker Desktop`): every path is inside its VM; Berth says so.
- Otherwise `rootFsNote` says why there is no path; `docker cp` is the way out.

<!-- TODO(linux): check the derived rootfs path on docker-ce with the containerd image store, and with rootless Docker, where the mount lives in RootlessKit's namespace. -->

## Build cache

Checked on 29.10.2 (containerd) and 28.5.2 (overlay2), and in the moby and BuildKit sources:

- Both endpoints see only the builder inside the Engine (buildx's `docker` driver, which compose uses by default). The cache of builders made with `docker buildx create` lies in their own containers' volumes and is not in this API.
- Records with `Shared` are layers that images hold too: deleting them frees nothing. `TotalSize` counts them from API 1.52 on, and the SDK leaves them out before, so Berth sums the records itself (`Verbose`).
- A prune without `all` takes records that are not `InUse`, not `Shared` and not of type `internal` or `frontend` (the image of a `# syntax=` line). The Engine's `Reclaimable` counts the last two, so it promises more than a prune frees.
- A prune with `all` adds those and the shared ones, and reports the shared ones as freed although the images keep the space: 139 MB reported, 45 MB of it not shared. Berth does not offer it.
- A prune during a build skips what the build uses, and the build ends well; two prunes run one after the other.
- A build that makes an image ends with an image event. One that fails or has no image output (`--output type=cacheonly`) sends none, so the Images screen also measures again when a run in Berth ends.

## Platform notes

- Linux (target): `unix:///var/run/docker.sock`, or `DOCKER_HOST` for rootless. `/var/lib/docker` is readable by root only.
- Started from the GNOME menu, Berth gets the session environment, not `.bashrc`, so a `DOCKER_HOST` set there is missing.
- Windows (development only): Docker Desktop, named pipe `npipe:////./pipe/docker_engine`, reached through `client.FromEnv`. Volume mountpoints and overlay paths point inside Docker Desktop's VM and cannot be opened from Windows.

## Docker contexts

`client.FromEnv` ignores the current Docker context (`docker context use`), which rootless setups often rely on. `docker.Connect` therefore reads it itself when `DOCKER_HOST` is unset: `currentContext` from `$DOCKER_CONFIG/config.json` (default `~/.docker/config.json`); if it is set and not `default`, the endpoint `Endpoints.docker.Host` from `$DOCKER_CONFIG/contexts/meta/<sha256 hex of the name>/meta.json`, applied with `client.WithHost` on top of `FromEnv`. Any missing or unreadable file falls back to `FromEnv` alone, and so does an endpoint the SDK refuses (such as `ssh://`). TLS settings of a context are not read. Open in terminal passes `-H <DaemonHost>` and the container ID to `docker exec`, so the CLI reaches the same Engine.

## Compose CLI (scenarios, Open…, Dockerfile apps)

Only `internal/compose/cli.go` runs it, with an argument list, never a shell. Checked on Docker Compose v5.6.0:

- Global options in the `--name=value` form, so no value reads as an option: `docker compose --project-name=<p> --project-directory=<dir> --file=<f>... --profile=* --ansi=never`, then `--progress=plain` for `up` and `stop`, then `--` before service names. The command runs in the project folder.
- `--profile=*` enables every profile. Without it `config` leaves out services behind profiles, and when an always-on service depends on a profiled one, every command fails with `service "x" depends on undefined service "y": invalid compose project`.
- Services: `config --format=json`, the `services` map with `depends_on` (a map, also filled for `links`, `network_mode: service:` and `volumes_from`) and `profiles`. Warnings go to stderr, the JSON to stdout. Each `depends_on` entry has `condition` (`service_started`, `service_healthy`, `service_completed_successfully`) and `required` (false for optional dependencies, which may name a service the project does not define); `restart` only when set. A dependency cycle fails `config` itself: `dependency cycle detected: app -> cache -> web -> app`.
- The `com.docker.compose.depends_on` label (compose `pkg/compose/create.go`, checked on v5.6.0): `<service>:<condition>:<restart>` entries joined by `,`, in map order (not sorted), for example `seed:service_completed_successfully:false,cache:service_healthy:false`; empty when the service has none. It has no `required` flag (an optional dependency reads `app:service_started:false`) and no profiles. `up --no-deps` leaves it empty, as the scenario integration test's clean-up does, so the label graph can miss edges.
- `up --detach -- <svc>...` starts the named services and their `depends_on`, profiled ones included, and nothing else. A profiled service named explicitly starts even without `--profile`.
- Up all is the one command without `--profile=*`: `--project-name`, `--project-directory`, `--file`, `--ansi=never`, `--progress=plain`, then `up --detach` with no service list, so compose picks the services and honours `COMPOSE_PROFILES` from the environment or the project's `.env`. When every service is behind a profile that is off, compose prints only `no service selected` and exits 1; Berth says why instead.
- `stop -- <svc>...` stops only the named services, not the ones that depend on them; services without containers are skipped silently.
- Open…: `docker compose --project-directory=<dir> --file=<f> [--file=<override>] --profile=* --ansi=never config --format=json`; its `name` is the project name. The override (`compose.override.yaml` and the other three names) is added only when `<f>` is the file compose itself would pick in that folder. A YAML file that is no compose file fails with `additional properties 'x' not allowed`; an empty one with `empty compose file`.
- Dockerfile apps (`spec.go`): `--project-name=<p> --project-directory=<context> --file=- --ansi=never --progress=plain`, the JSON spec on stdin. `up --detach --build [--force-recreate]` builds and runs; `build` builds the image (build args, target and labels as `up --build` would) and creates nothing else; `up --detach --no-build --force-recreate` runs the image that is there, replacing a container of an older image (without `--force-recreate` compose may keep it). `build` does not read `env_file` (a missing one builds fine on v5.6.0), but Berth checks a linked env file before every compose run of an app, Build only included, so the settings fail the same way whatever the action. `config --quiet` checks the spec first when it links an env file (compose interpolates `env_file` values: `${X:-y}` is filled in, and `A=${BROKEN` fails with `failed to read <file>: Invalid template`). `docker run --env-file`, in Show the command, reads values literally: no quotes, no interpolation. Start, stop and remove use the Docker API, not compose, so they need no folder; the image goes by its name (`ImageRemove("<name>-app")`, no force), which only untags it while it has other names and fails while a container uses it, so Berth checks the users first and keeps such an image. Containers get `config_files=-` and `working_dir=<context>`. `$` in values must be `$$`; an absolute `build.dockerfile` outside the context works. Ports are `127.0.0.1:<host>:<container>/<proto>` (`127.0.0.1::<container>` lets Docker pick) unless the app publishes on all interfaces. Named volumes keep their own name through `name:`; compose labels them with the project, and Remove deletes the ones the user ticked.
- Cancel: an interrupt, then a kill after 10 s. On Windows the kill ends `docker.exe` but the `docker-compose` plugin it started runs on to the end.
