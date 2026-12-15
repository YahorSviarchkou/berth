# Architecture

One process. The Svelte UI runs in the system WebView (WebKitGTK on Ubuntu; WebView2 only while developing on Windows) and talks to the Go core through Wails bindings (calls) and Wails events (pushes). Only the Go core talks to Docker and to the operating system.

```mermaid
flowchart LR
  UI["Svelte UI<br/>Containers, Details, Images, Volumes"]
  Core["Go core<br/>docker, events, stats, logs, compose, desktop"]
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
| `internal/logs` | Log stream with `follow`, demultiplexing stdout and stderr, a ring buffer of the selected size, copy and export to a `.log` file read again from Docker |
| `internal/compose` | Project name, working dir and config files from container labels; Dockerfile path for images built by compose from the service's `build.context` and `build.dockerfile` |
| `internal/desktop` | Linux only: open a folder, open a terminal with `docker exec`, the Downloads folder, tray icon and menu; a stub elsewhere so development builds run |

## Lifecycle

- Start: connect to Docker, read the lists once, subscribe to `/events`.
- Screen shown: open its streams (and, for Containers, the list stats refresh). Screen left: cancel their contexts.
- Window minimized: cancel every stream and the stats refresh, keep `/events`. Restored: resync once.
- Window closed: hide to the tray, cancel every stream and the stats refresh but `/events`, keep the tray tooltip current. First close shows a one-time notification.
- Tray "Open Berth": show the window, resync once. Tray "Quit Berth": cancel everything and exit.
