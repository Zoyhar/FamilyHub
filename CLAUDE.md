# FamilyHub — notes for contributors and agents

- Plan and decisions live in the familyHub project doc `claude/familyhub-proposed-plan.md` (milestones M0–M5).
- Code, comments, commit messages and identifiers in English. Keep comments few: explain why, not what.
- `api/openapi.yaml` is the only API contract. After editing it run `make generate`; never edit `api.gen.go` or `web/src/lib/api/schema.d.ts` by hand. CI fails if generated code is stale.
- Server: Go, standard library first. SQLite through `modernc.org/sqlite`; migrations are numbered files in `server/internal/store/migrations` and must never be edited once released.
- Web: SvelteKit 3 SPA (Svelte 5 runes). Imports use `#lib/...` (not `$lib`). Every user-visible string goes through `t()` with keys in both `en.ts` and `fr.ts`; the i18n test enforces parity.
- Access control will live only on the server (audience model, M1); the client never decides permissions.
- Run `make check test` before committing.
