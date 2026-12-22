# Security

What FamilyHub protects, how, and what remains up to you. To report a problem, see [SECURITY.md](../SECURITY.md).

## What is worth protecting

Where children are and when, addresses, birthdates, photos, private events, and small secrets such as who gives what. All of it is in the `data` folder.

## Who might try

| Who | What stops them |
|---|---|
| **A stranger on the internet** | Nothing is open on your router. Cloudflare Access turns away anyone who isn't on your list, before they reach the server. The server then checks the signature, issuer, audience and expiry of Access's token on every request |
| **Someone on your home network** | The container publishes no port, and a request without a valid token is refused wherever it comes from |
| **A member curious about others** | Every request is checked against the audience of what it touches. What one may not see looks like it doesn't exist. Gift reservations are never sent to the recipient |
| **Someone who left** | They lose what was shared with the household, and the guardianship of its children unless they share another household. Notifications about it stop too |
| **A malicious website** | Requests from other sites are refused, the app can't be framed, and only its own scripts run |
| **A stolen phone** | Its own lock. The app keeps a copy of what its owner can see: remove their session in Cloudflare |

## What each party can see

- **Cloudflare** carries the traffic and decrypts it on the way, as for any site behind it. If that is a problem for you, FamilyHub isn't for you.
- **Push services** (Google, Apple, Mozilla, Microsoft) know that a device receives a message and when, not what it says: contents are encrypted for the device.
- **Address search** sends what is typed in the place field to OpenStreetMap's Photon server, or to Google with a key, from your server and without saying who typed it. `FAMILYHUB_PLACES=off` turns it off.
- **Whoever runs the server** can read everything. Data isn't encrypted on disk.

There are no analytics, and nothing is sent anywhere else.

## What is up to you

1. **Keep the list in Cloudflare Access short and current.** When someone must lose all access, remove their email there, revoke their sessions, *and* remove them from the households and groups in FamilyHub. Notifications don't go through Access.
2. **Protect the `data` folder:** readable by its owner only, on an encrypted volume if your NAS offers it.
3. **Keep a copy of `data/backups` on another device**, as well protected as the original, and try restoring it once.
4. **Update.** Images are rebuilt for each release; dependencies are watched automatically.
5. **Never use `FAMILYHUB_AUTH_MODE=dev`** on an instance others can reach: it trusts everyone.

## Known limits

- Members are trusted not to fill the disk: photos are limited in size and per item, not in total.
- Anyone who sees an event can edit it, and can add people to it, even when its creator chose who sees it.
- People taking part in an event keep seeing it after they leave the household, until they are removed from it.
- Repeated sign-in attempts are Cloudflare's business; FamilyHub only limits address searches and test notifications.
