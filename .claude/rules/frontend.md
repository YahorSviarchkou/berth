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
- No UI framework or component library without asking; plain Svelte and CSS first, to keep the bundle small.
