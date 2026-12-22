# FamilyHub — rules for contributors and coding agents

Self-hosted family organiser: a Go server with an embedded SvelteKit PWA, SQLite, behind Cloudflare Tunnel + Access.
Plan, milestones (M0–M5) and decisions live in the familyHub project doc `claude/familyhub-proposed-plan.md`.

## Workflow

- **Smallest change that does the task.** No unrelated refactors, renames of public symbols or drive-by reformatting.
- **Plan before non-trivial work:** list the files to touch, API/schema changes and edge cases first.
- **No new dependencies** (Go modules or npm packages) without asking first.
- **Git:** never commit to `main`. One branch per change, a pull request, and a green CI before merging. Commit messages in English, imperative mood.
- **Verify before finishing:** run the commands under *Verification* and report their real results. Never claim something passed if it wasn't run; if a step can't run (missing toolchain, no network), say so.

## Layout

```
api/openapi.yaml            single source of truth for the HTTP API
server/
  cmd/familyhub/main.go     wiring, config, graceful shutdown, `healthcheck`, `backup` and `restore` subcommands — keep it thin
  internal/config           environment variables → Config
  internal/auth             Cloudflare Access JWT verification, dev mode
  internal/store            SQLite: migrations, queries AND permission rules; domain errors
  internal/api              generated server (api.gen.go), handlers.go, convert.go (store ↔ API types)
  internal/server           HTTP assembly: middleware, sign-in gate, error → status mapping
  internal/webpush          Web Push encryption and VAPID, standard library only
  internal/notify           scheduler loop, sends what `store` queues; FR/EN texts of notifications (text.go)
  internal/backup           nightly copies of the database and photos, restore
  internal/webui            serves the embedded SPA (dist/ is filled by `make web`)
  internal/id               UUIDv7
web/src/
  lib/api/client.ts         the only place that calls fetch; types from generated schema.d.ts
  lib/i18n/                 en.ts, fr.ts, t()/tp()/errorMessage()
  lib/components/           shared UI (PersonRow, AudiencePicker, ShareMessage…)
  routes/                   pages
  service-worker/           offline shell
dev/Dockerfile, compose.dev.yml, dev.ps1/dev.sh, .devcontainer/   Docker-only development environment
```

New features follow this layout: SQL and permission rules in `store`, thin handlers in `api`, nothing domain-specific in `server`.

## API contract

- Change `api/openapi.yaml` first, then run `make generate`. Never edit `server/internal/api/api.gen.go` or `web/src/lib/api/schema.d.ts` by hand; CI fails if they are stale.
- Backend and frontend change together in the same branch when a shape changes.

## Go (server)

- Standard library first (`net/http`, `log/slog`, `encoding/json`, `errors`, `context`). Current dependencies: `modernc.org/sqlite`, `coreos/go-oidc`, `oapi-codegen` (+ runtime, nullable).
- `ctx context.Context` is the first parameter of anything doing I/O; never replace a request's context with `context.Background()`.
- Errors: wrap with `fmt.Errorf("doing x: %w", err)` where context helps, at least at package boundaries. Inspect with `errors.Is`/`errors.As`. Never ignore an error without a comment saying why it's safe.
- Domain errors come from `store`: `ErrNotFound`, `ErrForbidden`, `ErrNotInvited`, `*ConflictError` (stable `Code` such as `last_admin`), `*InvalidError`. Handlers just return them; `server.writeDomainError` maps them to 404/403/409/400. Keep error codes stable: the web app translates them.
- **Permissions live in `store`, only on the server.** Objects someone may not see return `ErrNotFound`, not `ErrForbidden`, so nothing leaks. Visibility of shared things goes through the audience model (`audience_entries`, `canSee`, `setAudience`); reuse it for lists and calendar.
- **Leaving a household** (`planRemoval`, `RemoveMember`): guardianship ends with the last household shared with the child, and calendars and lists shared with the household go to an admin.
- **Notifications** are queued by `store` (`notifications.go`) and described only when sent, so nobody is told about something they can no longer see. Never log endpoints: they are secret addresses.
- **SQLite runs with a single connection.** Inside `s.inTx(...)`, use only the `tx`: touching `s.db` there deadlocks.
- Lists in responses are never null: convert with `orEmpty` or `make` (`convert_test.go` checks it).
- Migrations are numbered files in `server/internal/store/migrations`. Never edit one that has been merged; add a new one.
- No global mutable state, no `init()`, no `panic` in request paths. Dependencies are passed in through constructors. Interfaces stay small and live where they are consumed.
- HTTP hygiene: explicit timeouts on servers and clients, bounded bodies (`MaxBytesReader` is already applied to `/api`), close rows and response bodies, never log tokens, JWTs or personal data beyond what's needed to debug.

## Web (SvelteKit 3, Svelte 5, TypeScript)

- TypeScript everywhere; runes only (`$state`, `$derived`, `$effect`, `$props`) — no legacy `$:` syntax.
- Imports use `#lib/...` with a `.js` extension for TS modules (`#lib/api/client.js`, `#lib/i18n/index.svelte.js`); `.svelte` components keep their extension.
- All HTTP goes through `api` in `lib/api/client.ts`. GET endpoints that should work offline use `cachedGet`.
- Every screen handles loading, empty and error states; show errors with `messageFor(error)`, never swallow them.
- **Every visible string goes through `t()`/`tp()`**, with the same keys and placeholders in `en.ts` and `fr.ts` (a test enforces it). French uses proper typography (« », ’, non-breaking space before : ; ? !).
- Mobile first: the app is used as an installed PWA on phones. Semantic HTML, labelled inputs, buttons for actions, no buttons nested in links.
- **Data from outside a component can be anything**: a cleared date input is `''` (check with `isWall`), URL parameters are free text, and phones still hold data written by older versions. Key `{#each}` by id only for our own server's lists; address suggestions may repeat.
- **Data kept on phones** (Dexie, cached answers): when a stored shape changes, `lib/stored.test.ts` fails and says what to do. Never clear `outbox` or `uploads`: they hold unsent changes.
- Never use `{@html}` on user data, never hardcode URLs or secrets, clean up listeners and timers in `onMount` returns or `$effect` teardowns.
- The service worker is registered as a **classic** script (`lib/pwa.svelte.ts`): browsers request module workers without cookies, so Cloudflare Access would refuse them.
- The service worker never caches `/api/*`; navigation is network-first so an expired Access session can reach the login page.

## Style

- Code, identifiers, comments and commits in English. Few comments: explain *why*, not *what*. A short doc comment on shared utilities and exported functions is welcome.
- Tests: table-driven where it fits. Store tests use a real SQLite database (`openTest`, the `newFamily` scenario); cover the happy path, invalid input, missing or invisible resources, and permission refusals.
- End-to-end specs call `setUpFamily()` and open pages with `as()`: any page that throws, logs an error or shows the crash page then fails the test. `robustness.spec.ts` opens every route found in `src/routes`; give a new `[param]` its id there.

## Verification

Run what your change touches, and report the results:

```sh
make generate && git diff --exit-code   # generated code is up to date
cd server && go vet ./... && go test -race ./...
cd web && pnpm check && npx tsc -p src/service-worker --noEmit && pnpm test && pnpm build
```

`make check test` runs the vet, type checks and tests of both sides.

**The maintainer develops on Windows with Docker only.** When Go, Node or pnpm aren't installed on the machine you run on, run every command above inside the dev container instead of installing toolchains: `.\dev.ps1 <command>` (PowerShell) or `./dev.sh <command>`, e.g. `.\dev.ps1 make check test`. Never install Go, Node or other stacks on the host to work around it.

## Local development

```sh
docker compose -f compose.dev.yml up serve   # Docker only: API :8080 + web :5173
# or, with Go and Node installed locally:
cd web && pnpm install && cd ..
make dev-server   # API on :8080, dev identity dev@example.com (DEV_EMAIL=... to change)
make dev-web      # http://localhost:5173, proxies /api to :8080
```

In dev mode, the first identity to call the API bootstraps the instance; others need an invitation. Send `X-Dev-User: someone@example.com` to act as another user.
