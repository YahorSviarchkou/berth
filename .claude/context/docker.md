# Docker API in Berth

What Berth reads from the Docker Engine API and how. Check the SDK docs before using anything not listed here.

## Endpoints

| Need | Endpoint (SDK) | Notes |
|---|---|---|
| Containers list | `GET /containers/json?all=1` (`ContainerList`) | Ports, state, status text, labels |
| One container | `GET /containers/{id}/json` (`ContainerInspect`) | Env, mounts, network; `GraphDriver.Data.MergedDir` for the root filesystem path, which depends on the image store (below) |
| Actions | `start`, `stop`, `restart`, `DELETE /containers/{id}` | Remove of a running container needs `force`; ask the user |
| Stats | `GET /containers/{id}/stats` | `stream=false` returns after a second sample (about a second), so CPU % can use `precpu_stats`; do not use `one-shot`. The list refreshes running containers about every 5 s while the Containers screen is visible and the window is shown, with at most 4 requests in flight |
| Logs | `GET /containers/{id}/logs` | `follow`, `tail`, `timestamps`; non-TTY output is multiplexed with 8-byte headers (`stdcopy`) |
| Events | `GET /events` | Filter `type=container,image,volume`; one subscription for the app |
| Images | `GET /images/json` | Empty `RepoDigests` usually means built locally (a local build that was pushed has a digest too). Dangling means untagged (`dangling=true`), whether or not a container uses it |
| Volumes | `GET /volumes` (`VolumeList`) | Fast; "Used by" comes from the mounts in the containers list |
| Volume sizes | `GET /system/df` (`DiskUsage`, volumes only) | Slow on large data: a separate call, only while the Volumes screen is open; a missing size is `-1` |
| Prune | `POST /images/prune`, `POST /volumes/prune` | Image prune removes dangling images that no container uses; show what will go before calling |

## Labels

| Label | Used for |
|---|---|
| `com.docker.compose.project` | Group containers by project |
| `com.docker.compose.project.working_dir` | Folder of the compose project |
| `com.docker.compose.project.config_files` | Compose files, comma-separated |
| `com.docker.compose.service` | Service name; its `build.context` and `build.dockerfile` in the compose files give the Dockerfile path |
| `org.opencontainers.image.source` | Image source when set by the build |

<!-- TODO(discuss): reading build.context/build.dockerfile needs a YAML parser, a new dependency. Options: gopkg.in/yaml.v3 with a minimal read of services.<name>.build (no interpolation, override files merged by hand, "path unknown" otherwise), or compose-go (exact, but heavy). -->

## Image store

Newer Docker Engine releases can use the containerd image store instead of the classic `overlay2` graph driver; `docker info` shows which one (`Storage Driver`, and `driver-type: io.containerd.snapshotter.v1` for containerd). With containerd, `GraphDriver` may not point at `/var/lib/docker/overlay2/.../merged`, and `RepoDigests` and `system df` sizes can differ. Check both engines in stage 1 and update this file.

<!-- TODO(linux): check which image store docker-ce on the target Ubuntu uses, and what ContainerInspect returns for the root filesystem path with it. -->

## Platform notes

- Linux (target): `unix:///var/run/docker.sock`, or `DOCKER_HOST` for rootless. `/var/lib/docker` is readable by root only.
- Started from the GNOME menu, Berth gets the session environment, not `.bashrc`, so a `DOCKER_HOST` set there is missing. `client.FromEnv` also ignores the current Docker context (`docker context use`).
- Windows (development only): Docker Desktop, named pipe `npipe:////./pipe/docker_engine`, reached through `client.FromEnv`. Volume mountpoints and overlay paths point inside Docker Desktop's VM and cannot be opened from Windows.

<!-- TODO(discuss): support Docker contexts? If DOCKER_HOST is unset, Berth could read currentContext from ~/.docker/config.json and the endpoint from ~/.docker/contexts/meta/. Needed for rootless setups configured with `docker context use rootless`. -->
