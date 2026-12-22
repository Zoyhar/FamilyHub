# Architecture

How FamilyHub works, and why it is built this way. The code layout and its rules are in [CLAUDE.md](../CLAUDE.md); the HTTP API in [api/openapi.yaml](../api/openapi.yaml).

```
phone / PC (PWA: local copy, unsent changes, service worker)
      │ HTTPS
Cloudflare: Access (who gets in) → Tunnel
      │
familyhub container
      ├─ web app, embedded in the binary
      ├─ API: sync, members, photos, settings
      ├─ scheduler: reminders and notifications ──► push services (Google, Apple, Mozilla…)
      ├─ backups, every night
      └─ /data: familyhub.db (SQLite), media/ (photos), backups/
```

## Choices

| Choice | Why |
|---|---|
| One Go binary with the web app inside | Nothing else to install, run or keep in step; little memory on a NAS |
| SQLite, without CGO | A family writes little; one file to back up; builds for amd64 and arm64 without a C toolchain |
| A web app rather than native ones | One code base for iPhone, Android and PC, no app stores, installable and usable offline |
| Cloudflare Access for signing in | No password to store or lose, and strangers don't reach the server at all |
| Few dependencies | Less to update and to trust. Web push, for example, is written with the standard library |

## Who sees what

Everything that can be shared (calendars, events, lists, birthdates) has an **audience**: people, households or groups. The rules live in one place, `server/internal/store`, and are applied by the server only: the app just shows what it receives. Something one may not see is reported as missing, never as forbidden.

- **Households** are independent. Someone can belong to several, and **groups** cross their boundaries.
- **Child profiles** have no account. Their guardians act for them, for as long as they share a household. A profile can later become an account without losing anything.
- **Gift lists** hide reservations, and what givers write, from the recipient. The server never sends them.
- **When someone leaves a household**, the calendars and lists they shared with it go to an admin; private ones stay theirs.

## Sync

The app works on a local copy (IndexedDB). Every change goes to a queue on the device, is shown at once, and is sent with `POST /api/v1/sync` when possible.

- Each change has its own id, so sending it twice is harmless. It carries only the fields that changed: two people editing different fields of the same event both win, and for the same field the last to arrive does.
- The device says which versions it holds. The server answers with the lists and events that changed, and with what the device may no longer see.
- A change the server refuses is undone on the device, with the reason, and doesn't block the others. "This and following" is two changes that are accepted or refused together.
- Photos are resized on the phone, which also removes their location, and are sent one by one after the changes they belong to.

## Dates and repetition

Events store local times and a time zone, not instants: a weekly 18:30 stays at 18:30 when the clocks change. Repeating events use the standard rules of calendars (RFC 5545), expanded both on the server, for reminders, and on the phone, for display offline. A changed date is stored as its own event, tied to its series.

## Notifications

A loop looks every 20 seconds for what is due, and queues it in the database so that nothing is sent twice. The text is written at the last moment, for what the person may still see then, in their language. A notification that can't be delivered is tried again until it is no longer of use.

## Working behind Cloudflare Access

Some lessons that are easy to lose:

- The **service worker is a classic script**. Browsers request module workers without cookies, so Access would answer with its login page.
- The **manifest** needs `crossorigin="use-credentials"`, for the same reason.
- **Pages are fetched from the network first**, so an expired session can reach the login page. The local copy is used when the network fails.
- `/api` is never cached by the service worker, so the app sees real errors.

`web/e2e/access.spec.ts` runs the app behind a gate that behaves like Access.
