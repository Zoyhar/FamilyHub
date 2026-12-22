# Deployment: NAS + Cloudflare Tunnel + Cloudflare Access

FamilyHub never opens a port on your router. Cloudflare Tunnel carries traffic from Cloudflare to the container, and Cloudflare Access decides who gets in. The app then verifies the identity token Access attaches to every request, so even a request that reached the container another way (e.g. from your LAN) is rejected without it.

## 1. Cloudflare Access: who can sign in

In the Cloudflare dashboard → **Zero Trust**:

1. **Settings → Authentication → Login methods**
   - Add **Google** (needs a Google OAuth client; the dashboard links the guide).
   - Keep **One-time PIN** enabled as backup (code sent by email).
   - Each person must use the same email address with both methods: FamilyHub identifies users by email.
2. **Access → Applications → Add an application → Self-hosted**
   - Application domain: e.g. `hub.example.com`.
   - Session duration: a long one (e.g. **1 month**) so the installed app rarely asks to sign in again.
   - Identity providers: Google and One-time PIN.
   - Policy: **Allow**, include **Emails** — list the invited family members (or an Access group).
3. Open the application's **Overview** tab and copy the **Application Audience (AUD) Tag** → `CF_ACCESS_AUD`.
4. Your team domain (Settings → Custom pages, e.g. `myteam.cloudflareaccess.com`) → `CF_ACCESS_TEAM_DOMAIN`.

The free Zero Trust plan covers up to 50 users. Children's managed profiles don't sign in and don't count.

## 2. Cloudflare Tunnel: how traffic reaches the NAS

1. **Networks → Tunnels → Create a tunnel → Cloudflared**, name it (e.g. `nas`).
2. Copy the token from the install command (the long string after `--token`) → `CF_TUNNEL_TOKEN`.
3. **Public hostname**: `hub.example.com` → service `HTTP` → `familyhub:8080`.

If a `cloudflared` container already runs on the NAS for other services, you can reuse it instead: remove the `cloudflared` service from the compose file, attach the `familyhub` service to that tunnel's Docker network, and point the public hostname to `familyhub:8080`.

## 3. Run on the NAS (UGREEN, Synology, any Docker host)

```sh
mkdir -p /volume1/docker/familyhub && cd /volume1/docker/familyhub
curl -O https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/docker-compose.yml
curl -o .env https://raw.githubusercontent.com/Zoyhar/FamilyHub/main/deploy/.env.example
mkdir -m 700 data   # create it yourself: if Docker creates it, it is owned by root
id           # note your uid and gid and put them in PUID/PGID in .env (on UGREEN the gid is often 10, not 1000)
# edit .env
docker compose up -d
docker compose logs -f familyhub
```

On UGREEN NAS you can also paste the compose file into **Docker → Project → Create**, with the same `.env` values.

**Reusing an existing cloudflared container:** drop the `cloudflared` service and `CF_TUNNEL_TOKEN`, attach `familyhub` to the Docker network your `cloudflared` already uses (declared as `external: true`), and point the tunnel's public hostname to `http://familyhub:8080`. Port 8080 is inside the container only and doesn't clash with other containers, since nothing is published on the NAS.

The `data` folder holds `familyhub.db` (SQLite) and `media/` (list photos, already resized to 2048 px). FamilyHub makes its own backups of both, see §8.

## 4. Install the app on phones

Open `https://hub.example.com`, sign in, then:

- **iPhone/iPad (Safari):** Share → *Add to Home Screen*. Required for notifications.
- **Android (Chrome):** menu → *Install app*.

## 5. First sign-in and inviting people

- **The first person to sign in** becomes the first user of the instance and is asked to create a household. Sign in yourself before inviting anyone.
- **Everyone else needs an invitation.** A household admin invites an email address from the household page (Members → household → *Invite someone*). That email must **also** be allowed by your Cloudflare Access policy, otherwise Access stops them before they reach FamilyHub. Then send them the app link.
- When they sign in, their account is created and the invitation accepted automatically. People who already have an account see the invitation on their home screen and choose to join.
- **Children** without an email get a *child profile* (household page → *Add a child profile*). Later, a guardian can give them their own account from the child's page: the invitation goes to the child's new email address and the profile, with everything attached to it, becomes theirs on first sign-in.
- **When someone leaves a household**, they look after its children only if they share another household with them: a guardian can add a child to a second one from the child's page. The calendars and lists they shared with the household go to an admin; private ones stay theirs. To shut someone out completely, also remove their email from the Cloudflare Access policy.

## 6. Address search (optional)

When someone types a place in an event, FamilyHub suggests addresses and the event then links to Google Maps. The search runs on the server, so keys never reach phones:

- **Without configuration** it uses OpenStreetMap through the public [Photon](https://photon.komoot.io) server: free, no key, good for streets and towns, weaker for shops and venues.
- **With a Google key** it uses Google Places, which knows businesses, schools and sports halls. A family stays far below the free monthly usage, and the caps below make sure it stays free.
- `FAMILYHUB_PLACES=off` disables suggestions; the place is then plain text.

Getting a Google key:

1. In the [Google Cloud console](https://console.cloud.google.com/), create a project (e.g. *familyhub*) and link a billing account. Google requires one even for free usage.
2. *APIs & Services → Library*: enable **Places API (New)** only.
3. *APIs & Services → Credentials → Create credentials → API key*. Edit the key: under *API restrictions*, choose *Restrict key* → **Places API (New)**. Leave *Application restrictions* on *None*: the calls come from your NAS, whose address may change.
4. Caps, so a bug or a leaked key can't cost money: *APIs & Services → Places API (New) → Quotas & System Limits*, then lower the per-minute (and, where offered, per-day) limits of *Autocomplete* and *Get Place* to a few dozen per minute. FamilyHub also limits each person to 30 searches a minute.
5. *Billing → Budgets & alerts*: create a budget of 1 € with an email alert at 50 %.
6. Put the key in `.env` as `GOOGLE_PLACES_KEY=…` and run `docker compose up -d`. The start-up log line shows `places=google`.

Suggestions use Google's autocomplete sessions: typing and then picking one suggestion is billed as a single *Place Details Essentials* request. Should Google refuse (quota reached, key revoked), typing keeps working and the place is saved as typed.

## 7. Notifications

Nothing to configure: the server creates its own key at the first start and keeps it in the database. Each person turns notifications on under *Settings → Notifications*, on every device they want to be reached on.

- **iPhone and iPad** (iOS 16.4 or later): add FamilyHub to the Home Screen first and open it from there; Safari tabs can't receive notifications.
- **Outgoing HTTPS** must be allowed from the container: messages go through the browser maker's push service (Google, Apple, Mozilla, Microsoft). They are end-to-end encrypted, so those services can't read them.
- **Restoring a backup** keeps the key. Starting with an empty database creates a new one, and everyone has to turn notifications on again.
- A phone that was offline gets a reminder when it is back, until 30 minutes before the next reminder of that event, or until the event starts.
- An alarm missed while the server was off still rings if it is at most 15 minutes late; birthdays and to-dos due that day, up to 3 hours.

Use *Send a test* in the settings to check a device. The server log has a line for every reminder: `notification sent`, `notification not delivered` with the push service's reason, or `no device has notifications on`.

## 8. Backups

Every night after 3:00 (or at the next start, if the NAS was off) FamilyHub copies its database and photos to `data/backups`:

- one `…_daily.db` file per night, the last 14 (`FAMILYHUB_BACKUP_KEEP`);
- `media/`, the photos, including deleted ones for as long as a backup refers to them;
- a `…_before-upgrade.db` file each time a new version changes the database.

Each copy is checked before it counts as a backup. The log says `backup made` or `backup failed`.

**Keep a copy elsewhere.** On the same disk, backups protect against mistakes, not against a dead or stolen NAS. Either point your NAS's backup tool (to another device or a cloud) at `data/backups`, whose files are always complete, or mount a folder of another disk there, as shown in `docker-compose.yml`. Don't let a tool copy `data/familyhub.db` itself: a copy made while the app writes can be unusable. Backups hold everything the family wrote: keep them private.

```sh
docker compose exec familyhub /familyhub backup           # one more, now
docker compose run --rm familyhub restore                 # list them

# Restore: the app must be stopped
docker compose stop familyhub
docker compose run --rm familyhub restore latest          # or a name from the list
docker compose up -d
```

What was changed after the backup is lost, except changes still waiting on a phone that was offline. The replaced database isn't deleted: it is moved to `data/replaced_…`, which you can remove once all is well. Phones fetch everything again by themselves.

**Moving to a new NAS:** set up FamilyHub there, copy the `backups` folder into the empty `data` folder, and restore.

## Updating

```sh
docker compose pull && docker compose up -d
```

Database migrations run automatically at start-up. `FAMILYHUB_TAG` chooses what you follow:

| Tag | What you get |
|---|---|
| `latest` | every release (the default) |
| `1.0` | fixes to version 1.0 only |
| `1.0.0` | exactly that version |
| `edge` | every change as it is merged: for trying things out, not for a family that relies on it |

Read the [release notes](https://github.com/Zoyhar/FamilyHub/releases) before a new major version. Before an upgrade changes the database, FamilyHub makes a backup of it. An older version refuses a database upgraded by a newer one: to go back, restore the `before-upgrade` backup with the older version (§8).

## Troubleshooting

| Symptom | Likely cause |
|---|---|
| `401 unauthenticated` on `/api/v1/me` | `CF_ACCESS_AUD` or `CF_ACCESS_TEAM_DOMAIN` doesn't match the Access application, or the request didn't go through Access. |
| App won't install / manifest error in console | The hostname is not covered by the Access application, or a proxy strips cookies on `/manifest.webmanifest`. |
| `open database: … unable to open database file (14)` or "permission denied" on `/data` | The `user:` of the container doesn't own the `data` folder. Run `sudo chown -R "$(id -u):$(id -g)" data` and set `PUID`/`PGID` (or `user:`) to the same values. |
| `manifest unknown` when pulling | The tag doesn't exist yet. `latest` and version tags come from GitHub releases; `edge` follows `main`. |
