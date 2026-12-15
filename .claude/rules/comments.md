---
paths:
  - "**/*.go"
  - "frontend/src/**"
---

# Comments

- Comment why, not what. Write no comment when names and code already say it.
- Inline comments only for non-obvious logic: Docker API quirks, workarounds, ordering constraints, platform differences.
- Go: a doc comment on every exported identifier, starting with its name (`// EventHub batches ...`). The first sentence is the summary. Skip doc comments that only restate the name.
- TypeScript/Svelte: comments only where the code is not obvious; no JSDoc that repeats the types.
