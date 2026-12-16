# Platforms

Berth targets Ubuntu 22.04 with `docker-ce` and nothing else. Windows with Docker Desktop is a temporary development host: Berth must build and run there under `wails3 dev`, but it gets no features of its own. Releases also carry that build as a zip for developers, to look at the UI on Windows (`berth-X.Y.Z-windows-amd64-developer.zip`, from the `windows` job in `.github/workflows/build.yml`): keep it building and its unit tests passing, and keep the Linux-only stubs' messages clear, but do not add Windows implementations for it.

- Ubuntu 22.04 ships WebKit2GTK 4.1, not WebKitGTK 6.0: Linux builds use Wails v3's legacy GTK3 path, `-tags gtk3`, with `libgtk-3-dev` and `libwebkit2gtk-4.1-dev`. Wails announced that this path will go away (it is still in v3.1.0): check it on every Wails upgrade, and pin the last version that has it until the target moves to Ubuntu 24.04.

- Connect to Docker only through `docker.Connect`: `client.New(client.FromEnv)` from `github.com/moby/moby/client`, plus `client.WithHost` for the current Docker context when `DOCKER_HOST` is unset (`.claude/context/docker.md`); API version negotiation is on by default. Never hard-code `/var/run/docker.sock` or the Windows named pipe.
- The one exception is `internal/compose/cli.go`, which runs `docker compose` for scenarios with `DOCKER_HOST` set to the endpoint of the client `docker.Connect` made. It is cross-platform and lives outside `internal/desktop`; nothing else runs the compose CLI.
- OS-specific code lives in `internal/desktop` (and only there): the implementation in `*_linux.go`, and a `//go:build !linux` stub in `*_other.go` that returns an "available on Linux only" error. Callers use one interface and never check `runtime.GOOS`; the UI shows the stub's error as a short message. Write no Windows implementations.
- Folders open with `xdg-open`. The terminal opens with `x-terminal-emulator -e <cmd> <args...>`, fallback `gnome-terminal -- <cmd> <args...>`; the two take the command differently. Pass arguments as a list to `exec.Command`, never through a shell string.
- Open in terminal runs `docker exec`, so it needs the `docker` CLI on the `PATH`; when it is missing, say so instead of opening an empty terminal.
- Exports go to the Downloads folder from `xdg-user-dir DOWNLOAD`, fallback `~/Downloads`.
- Paths on the host: `filepath`, never string concatenation with `/`. Paths inside a container are always POSIX: `path`, not `filepath`.
- Open folder only for paths the user can read: bind mount sources and compose project folders. Volume mountpoints and container filesystems under `/var/lib/docker` are root-only (and inside Docker Desktop's VM during development): show them as text with Copy, and offer `docker cp` instead of opening them.
- Anything that cannot be checked on Windows gets a `// TODO(linux): …` and a line in the task summary.
