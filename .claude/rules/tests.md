---
paths:
  - "**/*_test.go"
  - "frontend/src/**/*.test.ts"
---

# Tests

Test Berth's own logic and its use of the Docker API, nothing else. Do not test Go, Svelte, Wails or the Docker SDK.

## What to test

- Pure logic with table-driven Go tests: grouping by compose project, image source detection, secret masking in env, the log ring buffer, event batching.
- Services against a fake Docker client (the interface from `go.md`).
- Integration with a real Docker: `testcontainers-go` starts small containers (`redis`, `hello-world`) and a compose project from `testdata/`; mark these tests with `//go:build integration` and run them with `go test -tags integration ./...`. They must pass on Ubuntu, and on Windows with Docker Desktop while development runs there.
- `internal/desktop` tests are Linux only (`//go:build linux`); the `_other.go` stub needs none.
- Frontend: only stores and helpers with logic; no snapshot tests of components.
- Every bug fix comes with a test that fails without the fix.

## What not to test

- Wails bindings that only forward to a service, generated bindings, plain structs.
