---
paths:
  - "**/*.go"
  - "go.mod"
---

# Go

- Go version from `go.mod`. Format with `gofmt`; `go vet ./...` stays clean.
- Errors: wrap with `fmt.Errorf("start %s: %w", name, err)`; no `panic` outside `main`. Errors that reach the UI are short sentences the user can act on.
- Every Docker call takes a `context.Context`. Streams (`/events`, stats, logs) end when their context is cancelled; whoever starts a goroutine owns its cancel function.
- No global state. Services are structs built in `main.go` and passed by constructor.
- The Docker client sits behind a small interface in the package that uses it, so tests can fake it.
- Dependencies: the Go standard library, the Docker SDK, Wails, and `testcontainers-go` in integration tests; ask before adding anything else.
