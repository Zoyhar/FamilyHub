# FamilyHub

*[Version française](README.fr.md)*

A self-hosted family organiser — shared calendars, lists and members across several households — built as an installable, offline-capable web app (PWA) in French and English. It runs as a single small Docker container on a NAS, behind Cloudflare Tunnel and Cloudflare Access.

![Home, month view, list of events and a gift list, in French](docs/images/screenshots.jpg)

## Features

- **Members:** several households, groups across households, access by invitation only, profiles for children without an account, birthdays shared with the people you choose.
- **Calendar:** shared and personal calendars, repeating events (one date, from a date on, or all), participants, visibility per event, places with a Google Maps link, photos and comments.
- **Lists:** to-dos with an assignee and a due date, shopping lists, and gift lists whose recipient never sees what is reserved.
- **Notifications:** each person's own reminders, events that move or are cancelled, to-dos, birthdays, and quiet hours. They come through the browser's push service, end-to-end encrypted.
- **Offline first:** everything opens without a network, changes included; they sync when the phone is back online.
- **Yours:** one container and one folder on your own server, nightly backups, no tracking, no account anywhere but Cloudflare.

What it doesn't do: no calendar feed for other apps (ICS), no import from other organisers, no sign-in other than Cloudflare Access.

## Architecture

| Part | Technology |
|---|---|
| Server | Go, SQLite (pure Go driver), single static binary |
| Web app | SvelteKit (Svelte 5) SPA, embedded in the binary |
| API contract | [`api/openapi.yaml`](api/openapi.yaml), code generated for both sides |
| Identity | Cloudflare Access (JWT verified on every request) |
| Image | Distroless, `linux/amd64` + `linux/arm64`, published to GHCR |

```
browser/PWA ──► Cloudflare Access ──► Cloudflare Tunnel ──► familyhub container ──► /data (familyhub.db + media/)
```

More in [docs/architecture.md](docs/architecture.md) (how it works, and why) and [docs/security.md](docs/security.md) (what protects your data, and what doesn't).

## Deploy

You need a machine that runs Docker (a NAS will do), a domain managed by Cloudflare, and Cloudflare's free Zero Trust plan (up to 50 people who sign in).


See **[docs/deployment.md](docs/deployment.md)** for the full Cloudflare and NAS setup. In short:

```sh
mkdir familyhub && cd familyhub
curl -O https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/docker-compose.yml
curl -o .env https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/.env.example
mkdir -m 700 data
# fill in .env, then
docker compose up -d
```

### Configuration

| Variable | Default | Description |
|---|---|---|
| `FAMILYHUB_AUTH_MODE` | `cf-access` | `cf-access`, or `dev` for local development only |
| `FAMILYHUB_CF_ACCESS_TEAM_DOMAIN` | — | Access team domain, e.g. `myteam` or `myteam.cloudflareaccess.com` |
| `FAMILYHUB_CF_ACCESS_AUD` | — | Application Audience (AUD) tag of the Access application |
| `FAMILYHUB_DATA_DIR` | `/data` | Where the SQLite database and the `media/` photo folder live |
| `FAMILYHUB_LISTEN_ADDR` | `:8080` | HTTP listen address |
| `FAMILYHUB_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `FAMILYHUB_LOG_FORMAT` | `json` | `json` or `text` |
| `FAMILYHUB_BACKUP_DIR` | `/data/backups` | Where nightly backups go ([restoring](docs/deployment.md#8-backups)); `off` for none |
| `FAMILYHUB_BACKUP_KEEP` | `14` | How many nightly backups to keep |
| `FAMILYHUB_DEV_USER_EMAIL` | — | Identity used in `dev` mode |
| `FAMILYHUB_PLACES` | `google` with a key, else `osm` | Address search for events: `google`, `osm` or `off` |
| `FAMILYHUB_GOOGLE_PLACES_KEY` | — | Server-side Google Places API (New) key; never sent to browsers ([setup](docs/deployment.md#6-address-search-optional)) |
| `FAMILYHUB_PHOTON_URL` | `https://photon.komoot.io` | OpenStreetMap search server (Photon), e.g. a self-hosted one |

## Develop

Requirements: Go 1.27+, Node 22+, pnpm 10.

```sh
cd web && pnpm install && cd ..
make dev-server   # API on :8080, dev identity dev@example.com (DEV_EMAIL=... to change)
make dev-web      # web app on http://localhost:5173, proxies /api to :8080
```

Other targets: `make generate` (after editing `api/openapi.yaml`), `make test`, `make check`, `make build` (binary in `bin/` with the web app embedded), `make docker`.

In dev mode, add the header `X-Dev-User: someone@example.com` to act as another user.

End-to-end tests drive two users against a fresh dev server (empty data folder, `DEV_EMAIL=alice@example.com`): `cd web && pnpm exec playwright install chromium && pnpm test:e2e`.

### Develop with Docker only (Windows-friendly)

Nothing to install but Docker: Go, Node, pnpm, make and gcc live in a dev image (`dev/Dockerfile`).

```powershell
.\dev.ps1 make check test        # any command, inside the container (./dev.sh on Linux/macOS)
.\dev.ps1                         # a shell in the container
docker compose -f compose.dev.yml up serve   # API on http://localhost:8080, web on http://localhost:5173
```

The first run builds the image; Go and pnpm caches are kept in Docker volumes between runs. On Windows, clone the repo **inside WSL** (e.g. `\\wsl$\Ubuntu\home\you\FamilyHub`) rather than on `C:\`: file access and change detection are much faster there. If your WSL user isn't uid 1000, set `DEV_UID`/`DEV_GID` before the first build so generated files belong to you.

VS Code (Dev Containers extension) and other dev-container tools can also open the repo directly in this environment through `.devcontainer/`.

## Contributing

Issues and pull requests are welcome, in English or French. [CLAUDE.md](CLAUDE.md) holds the rules of the code base, for people and coding agents alike. Please report security problems [privately](SECURITY.md).

## License

[MIT](LICENSE)
