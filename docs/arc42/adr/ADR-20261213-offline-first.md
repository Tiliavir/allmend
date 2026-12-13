# ADR-20261213: Offline first, decided per view

Status: Accepted (2026-12-13)

Extends [ADR offline](ADR-20261112-offline.md). Once accepted, it replaces
that ADR's "Reading offline: network first"; outbox, scope of the offline
forms, logout and Schiffe versenken stay as decided there.

## Context
With "network first" every page waits for the server; a silent server (the
NAS seen from outside the home network) made Allmend slow (fixed in part by
PR #53). haken shows its data at once and syncs in the background, and
Markus wants Allmend to feel the same: always fast, usable, the system takes
care of syncs and updates. Not every view fits that; Schiffe versenken makes
no sense without a connection. So the strategy is decided per view. (stated,
2026-12-13)

Allmend renders HTML on the server. "Offline first" therefore means: show
the copy of the page kept on the device at once and fetch the current page
in the background. There is no client-side data model (unchanged).

## Decision

### Three strategies

| Strategy | Online | Offline |
| --- | --- | --- |
| **Kopie zuerst** | Copy at once, current page fetched in the background (see "Newer page") | Copy |
| **Server zuerst** | Server; its copy only after a short wait (PR #53) | Copy |
| **Nur online** | Server | Error page (as today) |

A view without a copy on this device always comes from the server.

### Per view (accepted as proposed, stated 2026-12-13)

| View | Strategy | Why |
| --- | --- | --- |
| Start page | Kopie zuerst | Links change rarely. |
| Seiten: tree, page (incl. shopping list) | Kopie zuerst | Read most; newer page arrives in the background. |
| Seiten: edit, rights, move, versions | Server zuerst | Edit carries the page version; a stale form would be rejected even online. |
| Velo: overview, tours, bikes, repairs, goals | Kopie zuerst | |
| Ausgaben: groups, entries, archive, statistics | Kopie zuerst | |
| Arbeitswege: overview | Kopie zuerst | |
| Arbeitswege: edit a year | Server zuerst | Carries the year's version. |
| Finanzen: all overviews and details | Kopie zuerst | Prices change once a day; the age is shown. |
| Orte: lists, trips, timeline, map page | Kopie zuerst | Map tiles still need a connection. |
| Orte: history imports | Server zuerst | File upload. |
| Forms for something new (every `…/neu`) | Kopie zuerst | Empty form; offline forms go to the outbox. |
| Other edit forms (`…/bearbeiten`, Ausgaben entry) | Server zuerst | They show stored values to change. |
| Konto, Verwaltung | Server zuerst | Accounts and rights must be current. |
| Schiffe versenken, login, logout | Nur online | Unchanged. |

The list lives in Go next to `offlineWrites` (one source, written into the
worker); a route not listed is **Server zuerst**, so a new view is never
stale by accident.

### After saving
A successful POST (redirect) drops the copies of its module, so the page
after saving — and every other page of that module — comes from the server
and shows the change. (Without this, the redirect would show the old copy.)

### Newer page
The worker compares the page from the server with the copy (hash of the
HTML). The same: only the age is updated. Different: the page reloads by
itself as long as nothing was typed on it; otherwise it shows the hint
"Neu – aktualisieren". (stated, 2026-12-13)

### Keeping copies fresh
On every start of the app the worker refreshes all copies on this device in
the background, one after another (not in parallel, to spare a weak
connection). Periodic Background Sync exists only in Chromium, so it is not
relied on. (stated, 2026-12-13)

### Age
A chip in the header, next to the outbox counter, shows the state of a page
from a copy: the time while it is checked, "Offline · <date time>" when the
server is unreachable, "Neu – aktualisieren" when a newer page waits.
Tapping it reloads. A current page shows no chip. (variant B, stated,
2026-12-13)

### Outbox entries in lists
An entry saved offline also shows on the matching list page — Velo tours,
Ausgaben of the group, Arbeitswege — marked "noch nicht übertragen", until it
is transferred; like haken. (stated, 2026-12-13) The list template carries a
`<template>` for such a row, so the server still defines the HTML; the worker
only fills in the values of the outbox entry (as text, never as HTML) and
inserts the rows into the page it serves from the copy and into the page from
the server while the entry waits. A rejected entry shows as "nicht
übertragen" with a link to correct it.

## Why
- Every view that can be stale without harm is immediate, online too. (stated)
- Edit forms with versions stay Server zuerst: a stale version would turn a
  normal online save into a conflict.
- Default Server zuerst: forgetting a new view in the list costs speed, not
  correctness ("never shit in, shit out").
- Comparing the HTML needs no change in any handler.

## Consequences
- The worker gets the strategy list, the module invalidation and the
  comparison; e2e tests for each strategy.
- Online, a Kopie-zuerst view can show older data for a moment; the age
  display makes that visible.
- List templates of the three offline forms get a row `<template>`.
