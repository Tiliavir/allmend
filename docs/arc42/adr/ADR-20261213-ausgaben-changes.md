# ADR-20261213: Ausgaben: changes since the last visit

Status: Accepted (2026-12-13)

## Context
Sharing money builds on trust and transparency (stated, 2026-12-13): a
member must see what the others changed since their last visit. Today an
edit overwrites the entry (`UPDATE expense_entries`), so the old values are
gone, and a deleted entry simply disappears from every page. Nobody can
tell what was changed, by whom, or that something was deleted.

A prototype showed three ways (1A marks in the lists, 1B a box on top, 1C
a hint plus an own page); Markus chose 1A, 2A, 3abc, 4 yes, then 5B, 6 yes, 7A, 8A (2026-12-13).
All questions are answered.

## Decision
- **Every write of an entry is kept.** New append-only table
  `expense_changes` (one row per entry version: entry id, version, group,
  action, account, time, and the full entry as written: kind, date,
  description, category, amount, currency, payer) plus
  `expense_change_shares` (the shares of that version). *Store facts,
  derive status*: what changed between two versions is computed in Go by
  comparing them, never stored.
- **Actions**: `create` (form, offline outbox, import), `update`,
  `delete`, `book` (a monthly booking; no account: shown as "automatisch
  gebucht"), `baseline` (see migration).
- **The database refuses gaps and rewrites.** Triggers abort any `UPDATE`
  or `DELETE` on both tables, and abort an insert or update of
  `expense_entries` when no `expense_changes` row exists for the entry's
  new version. So the store writes the change row first, in the same
  transaction; a write path that forgets it fails in tests, not silently in
  production.
- **Recurring expenses the same way**: `expense_recurring_changes` (+
  shares) with `create`, `update`, `delete` (ended); the version bump of a
  monthly booking is recorded as `book` and not shown as a change of the
  definition.
- **What counts as a change** (decided, 3abc): entries created, edited,
  deleted; monthly bookings; recurring expenses created, changed, ended.
  Group rename and new members are not tracked.
- **Display** (decided, 1A): on the group page a short hint on top counts
  the new changes; rows in "Einträge" and "Wiederkehrend" are marked
  *neu*, *geändert* or *gelöscht*, the changed fields shown old → new in a
  line below the row; a deleted entry stays as a struck-through row. On a
  phone that line stays in view while the table scrolls sideways. The group
  list shows the count per group. The entry page lists all its versions
  (decided, 4).
- **Follow-ups** (decided, 5B, 6, 7A): the archive gets a filter
  "Gelöschte" with every deleted entry, read-only, with its versions; the
  hint shows the effect of the new changes on your balance per currency;
  it also counts changes in other currencies and in the archive and links
  there, where they are marked the same way. Deleted entries stay under
  "Gelöschte" for good, also once every member has seen them (8A; hiding
  them could follow later if the list grows).
- **Last visit** per member and group: table `expense_visits` (group,
  account, `seen_at`, `opened_at`). A change is *new* for an account when
  its time is after `seen_at` and someone else made it. Own changes are
  never new. *Seen* moves automatically (decided, 2A): opening the group
  page sets `seen_at` to the previous `opened_at` when the last opening is
  more than 30 minutes ago, then sets `opened_at` to now. So marks stay
  while you reload or add something, and are gone at the next visit.
- **Migration step** (no data loss): creates the tables and triggers,
  writes one `baseline` row (current state, `updated_by`/`updated_at`) for
  every existing entry, deleted ones included, and one visit row per member
  with `seen_at` = migration time. Edits made before the step have no old
  values; the history starts at the baseline. Checked with
  `migrate --dry-run` on a copy of real data.
- **Scope**: members only, like the rest of a group (membership checked in
  SQL). Read-only offline (no new entry in `offlineWrites`).
- Out for now: restoring a deleted entry, notifications (push, e-mail),
  changes to the group itself.

```mermaid
flowchart LR
  F[Form / outbox / import / booking] --> S[ausgaben.Service]
  S -->|recurring: same pattern| R[(expense_recurring_changes)]
  S -->|one transaction| C[(expense_changes + shares<br/>append-only)]
  S -->|same transaction| E[(expense_entries + shares)]
  C -. trigger: version must exist .-> E
  C --> D[diff of versions in Go]
  V[(expense_visits)] --> D
  D --> P[group page marks, group list,<br/>entry history]
```

## Implementation notes (2026-12-13)
- The triggers check that the recorded version has the same values as the
  row written, not only that it exists. The trigger on entry updates
  ignores `recurring_id` alone: ending a recurring expense clears it in its
  booked entries (`ON DELETE SET NULL`), which is no change of them.
- Times are compared in Go, not as strings in SQL (RFC 3339 with
  nanoseconds does not sort as text).
- The service worker renews the copies on the device with the header
  `Allmend-Hintergrund`; such a request is no visit (ADR offline-first:
  the copies are renewed on every start, without anyone looking).
- Deleted entries: in the archive (view "Gelöschte") and on their own page,
  read-only, with all versions.

## Why
An overwrite cannot be made transparent afterwards; only keeping every
version can. A snapshot per version (instead of a field-level log) keeps
the write path simple and the diff a pure function that is easy to test.
Triggers make "nothing changes unseen" a database guarantee, as the
architecture principle asks for stored data. Corresponds to *Store facts,
derive status* and to append-only event history (audit log).

## Consequences
- Every entry write gains one insert per version plus its shares: a few
  rows per family expense, negligible for SQLite.
- `expense_entries` stays the current state, so balances, archive and
  statistics are unchanged.
- The history only grows; there is no clean-up (deletion of data is out of
  scope, as for groups and members).
