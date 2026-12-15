# Platforms

Berth targets Ubuntu with `docker-ce` and nothing else. Windows with Docker Desktop is a temporary development host: Berth must build and run there under `wails dev`, but it gets no features of its own.

- Connect to Docker only through `client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())`. Never hard-code `/var/run/docker.sock` or the Windows named pipe.
- OS-specific code lives in `internal/desktop` (and only there): the implementation in `*_linux.go`, and a `//go:build !linux` stub in `*_other.go` that returns an "available on Linux only" error. Callers use one interface and never check `runtime.GOOS`; the UI shows the stub's error as a short message. Write no Windows implementations.
- Folders open with `xdg-open`. The terminal opens with `x-terminal-emulator -e <cmd> <args...>`, fallback `gnome-terminal -- <cmd> <args...>`; the two take the command differently. Pass arguments as a list to `exec.Command`, never through a shell string.
- Open in terminal runs `docker exec`, so it needs the `docker` CLI on the `PATH`; when it is missing, say so instead of opening an empty terminal.
- Exports go to the Downloads folder from `xdg-user-dir DOWNLOAD`, fallback `~/Downloads`.
- Paths on the host: `filepath`, never string concatenation with `/`. Paths inside a container are always POSIX: `path`, not `filepath`.
- Open folder only for paths the user can read: bind mount sources and compose project folders. Volume mountpoints and container filesystems under `/var/lib/docker` are root-only (and inside Docker Desktop's VM during development): show them as text with Copy, and offer `docker cp` instead of opening them.
- Anything that cannot be checked on Windows gets a `// TODO(linux): …` and a line in the task summary.
