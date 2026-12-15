# .claude

Configuration and context for Claude Code. The root `CLAUDE.md` stays short; details live here.

| Path | Loaded | Purpose |
|---|---|---|
| `../CLAUDE.md` | Always, at session start | Project summary, map, commands, working agreements |
| `rules/*.md` without `paths` | Always | Short global rules: language, git, TODOs, platforms |
| `rules/*.md` with `paths` frontmatter | Only when Claude works on matching files | Conventions per area: Go, comments, architecture, frontend, tests |
| `context/*.md` | Never automatically; read on demand | Reference: architecture, Docker API |
| `settings.json` | Always | No commit/PR attribution; the git commands from `rules/git.md` are allowed, `git clean` prompts |
| `settings.local.json` | Always, personal, git-ignored | Local overrides |

## Conventions

- English only.
- One topic per rule file, a few short bullets each. Long explanations go to `context/`.
- Scope a rule with `paths` whenever it applies only to some files, to keep the always-loaded context small.
