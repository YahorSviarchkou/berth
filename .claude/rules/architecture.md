---
paths:
  - "**/*.go"
  - "frontend/src/**"
---

# Architecture

Background: `.claude/context/architecture.md`.

- The frontend talks to Go only through Wails bindings and Wails events. It never reaches Docker, the file system or the network itself.
- `app.go` holds thin bindings: they validate input and call a service in `internal/`. No Docker logic in bindings.
- Packages under `internal/` do not import each other in cycles; `internal/desktop` imports nothing else from `internal/`.
- State that changes comes from Docker events through `internal/events`; the frontend never polls on a timer. The only timer is the list stats refresh in `internal/stats`, running while the Containers screen is visible and the window is shown.
- A binding that starts, stops, restarts or removes containers wraps the work in `notices.Acting`, or goes through the scenarios runner; otherwise the bell reports it as done outside Berth.
- A stream (stats, logs) is opened by the screen that shows it and closed when that screen goes away or the window hides to the tray.
- Destructive operations have their own binding that receives exactly what to delete, after the frontend has shown a confirmation.
- If a change seems to need edits in many packages to add one feature, stop and add a `// TODO(discuss)` with the reason.
