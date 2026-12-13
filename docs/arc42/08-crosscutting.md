# 8 Cross-cutting concepts

## Valid data only

Never "shit in, shit out": unexpected input is an error, never guessed,
defaulted or silently dropped. Validation happens at the interface where data
enters Allmend — HTTP forms, environment, file imports, external APIs —
and is backed by database constraints (`STRICT` tables, `CHECK`, foreign
keys). Hence everything stored is valid, and code reading the database does
not re-check it.

## No data loss

Backup before every migration, one transaction per start, optimistic locking
(`version`) on every editable record, confirmations for deletes, revisions for
pages. See the ADR on migrations and backup.

## Access

Module access per account; data scope per module fixed in code; repositories
filter by owner in SQL. See the ADR on access and data scope.

## Offline

Allmend keeps working while the server is unreachable (ADR offline). One
service worker (`ui/static/sw.js`, served as `/sw.js`) sits between browser
and server; online it changes nothing.

| Offline | What |
| --- | --- |
| Read + write | Ausgaben: add an entry. Arbeitswege: change a year. Velo: add a tour. |
| Read only | Every other page this account has opened on this device before. |
| Nothing | Schiffe versenken, login, logout. |

The list of offline forms is `offlineWrites` in `internal/webui/offline.go`;
the server writes it into the worker, so there is one source.

```mermaid
flowchart TD
  req[Request from the browser] --> kind{Kind}
  kind -->|GET page| net1{Server reachable?}
  net1 -->|yes| show[Show the page, keep a copy]
  net1 -->|no| copy{Copy on this device?}
  copy -->|yes| banner["Copy with banner<br/>„Offline – Stand vom …“"]
  copy -->|no| na["„Offline nicht verfügbar“"]
  kind -->|POST form| net2{Server reachable?}
  net2 -->|yes| normal[Normal POST/redirect/GET]
  net2 -->|no| list{Offline form?}
  list -->|yes| outbox["Outbox (IndexedDB)<br/>„Offline gespeichert“"]
  list -->|no| nm["„Änderung nicht möglich“"]
```

"Unreachable" is a network error, a timeout (8 s) or 502/503/504 (the reverse
proxy answers those when Allmend is down).

### Speed

A server that does not answer at all (the NAS seen from outside the home
network) costs a timeout, not a quick error. So the worker waits for it as
little as possible:

- **Static files** (`/static/…`) come from the cache first. The cache
  belongs to one version, and within a version they never change.
- **Reachability is remembered** in IndexedDB (also across restarts of the
  worker) until the server answers again. While it counts as unreachable, a
  page waits at most 1 s for the server before the copy is shown, and an
  offline form goes straight to the outbox; the transfer then tries the
  server at once.
- A request that timed out keeps running; a late answer still refreshes the
  copy and marks the server reachable, so the next page is current.
- The transfer has no time limit: a second send of the same key must never
  overlap a slow first one (the key is stored only after the handler).

### Transfer

On every page load and on the browser's `online` event the worker sends the
waiting entries one by one, as the original form request plus two headers.

```mermaid
sequenceDiagram
  participant P as Page (offline.js)
  participant W as Service worker
  participant S as Server
  P->>W: replay
  loop each waiting entry of this account, in order
    W->>S: POST original form + Allmend-Vorgang (UUID) + Allmend-Konto
    alt key already applied
      S-->>W: 303 to the first answer's target
    else applied now
      S-->>W: 303 (key stored after the handler)
    else rejected (422, 409, 403, …)
      S-->>W: form with error message
      Note over W: entry stays, marked "abgelehnt", answer kept
    else 401 or unreachable
      S-->>W: stop, entries stay
    end
  end
  W-->>P: counts → link in the header
```

- The server checks a replay like any request (forms, versions, access) and
  additionally: only the offline forms, a valid UUID, the header account is
  the session's account, a key never belongs to two accounts. A key is
  stored after the handler's redirect, not in its transaction (accepted
  risk of a duplicate after a crash, #24).
- A rejected entry is never dropped: the page "Nicht übertragen" (`/offline`)
  lists it; "Antwort ansehen" shows the server's answer — the form with the
  error and the user's values — and sending that form again replaces the
  entry. Or the user discards it.

### Cache and privacy

- Only pages with the header `Allmend-Konto` (logged in) and without
  `Cache-Control: no-store` are kept; pages with a one-time message are
  `no-store`. A different `Allmend-Konto` drops every copy.
- Outbox entries keep the account they were made with and are never sent
  with another one.
- Logout answers `Clear-Site-Data: "cache", "storage"` (copies, outbox and
  worker gone). The logout button warns first while entries are waiting.
- Cache names carry a hash of the static files, so a release drops old caches.
