# Git

## Commands

The agent runs git for the project; the owner does not need to be asked for any of the following.

- Branches: create work branches from `main` with `git switch -c`, switch, rename, and delete them once merged.
- Commits: `git add` and `git commit` on work branches, following the conventions below. The only commit made directly on `main` is the repository's first, since there is nothing to branch from yet.
- Remote (`origin` on GitHub): `fetch`, `pull`, `push` of work branches and of `main`, tags for releases.
- Merge a finished work branch into `main` once the checks that exist at that stage pass (`go test ./...`, `go vet ./...`, `npm --prefix frontend run check`), push `main`, then delete the branch locally and on `origin`.
- History: `rebase`, `commit --amend`, `reset`, `restore`, `stash`, `checkout`, `cherry-pick`, `revert` and force-push are allowed. Prefer `--force-with-lease` to `--force`.
- Never lose the owner's work: no reset, restore, stash, checkout or force-push over changes or commits you did not make. `git clean` prompts; run `git clean -n` first and say what it would delete.
- Read-only commands are always fine: `status`, `diff`, `log`, `show`, `blame`, `branch` (listing).
- `.claude/settings.json` allows these commands; personal overrides go to `settings.local.json`.
- In the task summary, list the commits (hash and header), pushes, merges and anything force-pushed.

## Branches

- `main` is the only long-lived branch. Work branches start from it: `feature/<short-name>`, `bugfix/<short-name>`.
- `<short-name>` is lowercase kebab-case, a few words, matching the stage or screen of the plan: `feature/container-list`, `bugfix/logs-stream-leak`.

## Commit messages

```
<type>(<scope>): <description>

<optional body: why, not what>
```

- `type`: `feat` | `fix` | `refactor` | `test` | `docs` | `chore`.
- `scope`: the Go package under `internal/` (`docker`, `events`, `stats`, `logs`, `compose`, `desktop`, `update`), `app` (main.go, app.go, bindings), `frontend`, `build` (go.mod, Wails config, packaging), `ci` (.github), `claude` (CLAUDE.md, AGENTS.md, .claude).
- One scope per commit: split changes that touch several areas, unless a binding and its frontend caller only make sense together (then use `app`).
- `description`: imperative, lowercase, no trailing period.
- The whole header is ≤ 72 characters.
- Body: optional, wrapped at 72 characters, explains why.
- Never add `Co-Authored-By`, "Generated with", session links or any other attribution trailers.

Examples:

```
feat(events): batch docker events into 100 ms frames

A compose up of ten services sent thirty separate updates and the
table redrew on every one.
```

```
fix(desktop): pass the command after -- to gnome-terminal
docs(claude): adapt agent rules to berth
```

