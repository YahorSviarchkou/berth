# Berth

Lightweight desktop GUI for the native Docker Engine: see containers grouped by compose project, start, stop, restart and remove them, read logs, environment and mounts, clean up images and volumes. It replaces Docker Desktop for everyday work on an Ubuntu machine without a VM. Go, Wails, Svelte with TypeScript, the official Docker Go SDK.

Private notes and links live in `local/`, which git ignores: `local/links.md` has the development plan and the UI design (every screen and the tray), `local/notes.md` working notes. Read them when a task needs that context. Never copy links or anything else from `local/` into tracked files.

## Platforms

- Target, and the only supported platform: Ubuntu with `docker-ce`. Berth is a Linux app; there is no macOS build.
- Windows: releases carry an unsupported `berth.exe` zip for developers who want to see the UI on Windows with Docker Desktop (built by CI, unsigned). It is the development build as is: no Windows features, no installer; Windows bugs are fixed only when the fix is shared code.
- Development, for now: Windows with Docker Desktop, with compose projects as test data. Berth must build and run there under `wails dev`, and everything that goes through the Docker API must work there, but Windows gets no features of its own.
- OS-specific behaviour (opening folders, the terminal, the Downloads folder, the GNOME tray, `/var/lib/docker` paths) is written for Linux only, behind the split in `.claude/rules/platform.md`, and verified on Ubuntu.

## Language

English for everything in the repository and in the app: code, identifiers, comments, commit messages, docs, UI texts, agent config. The owner may write to you in Russian; answer in the owner's language.

## Map

Planned layout; folders appear as the stages of the plan land.

| Path | What |
|---|---|
| `main.go`, `app.go` | Wails entry point and the bindings the frontend calls |
| `internal/docker` | Lists and actions over the Docker SDK |
| `internal/events` | One `/events` subscription, batching, fan-out to the frontend |
| `internal/stats` | Stats for the list, refreshed while it is visible; a stream for the open container |
| `internal/logs` | Log stream, copy and export; the merged logs of a compose project |
| `internal/update` | The check for a newer Berth release on GitHub: at startup, once a day while open, and on demand from the version popover or the tray |
| `internal/compose` | Compose project paths from labels, Dockerfile paths from `build.context` and `build.dockerfile`, the `docker compose` CLI for scenarios, compose files opened with Open… and Dockerfile apps (spec on stdin) |
| `internal/apps` | Dockerfile apps: parsing a Dockerfile (stages, `EXPOSE`, `ARG`), the run settings, the one-service compose spec and the equivalent `docker build && docker run` |
| `internal/scenarios` | The store in the user's config folder (scenarios, which carry their compose project, compose projects opened with Open…, and Dockerfile apps), the runner that runs them through the compose CLI, and the Launcher behind the Projects screen (Open…, saving, running and removing Dockerfile apps) |
| `internal/notices` | The Notifications panel: runs that ended, containers that failed or became unhealthy, compose projects started or stopped outside Berth, read from the events stream; batching, repeats, and whether each shows as a toast or a desktop notification |
| `internal/desktop` | Linux only: open a folder, open a terminal, desktop notifications, the Downloads folder, tray (`_linux.go`; `_other.go` stub for development builds) |
| `frontend/` | Svelte + TypeScript + Vite UI (no SvelteKit), one route per screen of the design |
| `.claude/` | Agent rules (`rules/`) and reference context (`context/`) |
| `local/` | Private notes and links, ignored by git |

Details: `.claude/context/architecture.md` (layers, data flow), `.claude/context/docker.md` (API endpoints and labels Berth relies on). Read them when the task touches those areas.

## Commands

Wails v3, CLI `wails3`.

- Run with hot reload: `wails3 dev` (or `wails3 task dev`)
- Build: `wails3 task build` (output in `bin/`); Linux builds add `-tags gtk3` through `build/linux/Taskfile.yml`
- Go tests and vet: `wails3 task test`, or `go test ./...` and `go vet ./...` (on Linux add `-tags gtk3`, as the Taskfile and CI do); format: `gofmt -w .`
- Integration tests (real Docker, `berth-dev` only): `go test -tags integration ./...` (`integration,gtk3` on Linux)
- Frontend checks: `npm --prefix frontend run check`
- Bindings: `wails3 task common:generate:bindings` regenerates `frontend/bindings` (tracked)
- Test compose stand: `wails3 task stand:up` / `wails3 task stand:down`

## Working agreements

- Keep it light: streams only while their screen is visible, and no polling timers except one: the list stats refresh (about every 5 s, only while the Containers screen is visible and the window is shown). See the plan, section "Performance". A change that adds background work needs a reason in the PR.
- Never call the Docker socket from the frontend and never open a network port: the frontend talks to Go through the Wails bindings only. The local `wails dev` server is the one exception, and only in development.
- Destructive actions (remove, prune) always confirm and say what will be deleted.
- Run `git status` before editing and never discard or stash changes you did not make.
- No issue tracker: tasks come from the plan and the owner's requests. The agent runs git for the project: branches, commits, push, merges into `main` and history rewrites, without asking. Rules and conventions: `.claude/rules/git.md`.
- Doubts found during a task go into a `// TODO(discuss): …` comment right away and into the task summary.
