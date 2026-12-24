---
paths:
  - "frontend/**"
---

# Frontend

- Plain Svelte + Vite with TypeScript, as in the Wails template; no SvelteKit. `strict` on. `npm --prefix frontend run check` stays clean.
- One route per screen of the design (Containers, Container details with its tabs, Images, Volumes): screens in `frontend/src/routes`, a small hash router in `frontend/src/lib`. Match the design's spacing, colours and texts; shared colours and fonts are CSS variables in one file.
- Data comes from stores fed by Wails events; components do not call Go on mount in loops or on timers.
- Lists that can grow past a few hundred rows render virtually.
- Every destructive button opens a confirmation that names what will be removed.
- Action icons are coloured by what the action does, never by state, through the classes in `theme.css`: `start` (green icon at rest), `restart` (blue on hover and focus), `stop` (amber on hover and focus), `del` (red on hover and focus), on `.ib`, `.btn` and, as `lead start`, menu items. Disabled buttons stay uncoloured. State is shown only by the status dot and text, and a start action is never green next to something that already runs: a group or project that runs whole offers a neutral Stop all, a scenario that runs whole offers Restart, and an Up that would only apply changes is neutral and sits in the ⋯ menu (`scenarioRunning`, `projectRunning` in `scenarios.svelte.ts`).
- A failed container has a hollow red dot and red text, an unhealthy one an amber dot and mark, always with the exit code or a word beside the colour. `issueOf` in `lib/containers.ts` is the one rule for both; 130, 137 and 143 are an ordinary stop, not a failure. `failed` in `internal/notices` goes by the same codes: change them together.
- No UI framework or component library without asking; plain Svelte and CSS first, to keep the bundle small.
