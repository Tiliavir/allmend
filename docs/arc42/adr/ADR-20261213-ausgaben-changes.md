# ADR-20261213: Ausgaben: changes since the last visit

Status: Proposed

## Context
Sharing money builds on trust and transparency (stated, 2026-12-13): a
member must see what the others changed since their last visit. Today an
edit overwrites the entry (`UPDATE expense_entries`), so the old values are
gone, and a deleted entry simply disappears from every page. Nobody can
tell what was changed, by whom, or that something was deleted.

Prototype with three ways to show it (1A list, 1B box, 1C hint + own page):
see the open questions in [OPEN.md](../../../OPEN.md). This ADR is the part
that holds for every variant.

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
- **Last visit** per member and group: table `expense_visits` (group,
  account, `seen_at`, `opened_at`). A change is *new* for an account when
  its time is after `seen_at` and someone else made it. Own changes are
  never new. How `seen_at` moves is open question 2.
- **Migration step** (no data loss): creates the tables and triggers,
  writes one `baseline` row (current state, `updated_by`/`updated_at`) for
  every existing entry, deleted ones included, and one visit row per member
  with `seen_at` = migration time. Edits made before the step have no old
  values; the history starts at the baseline. Checked with
  `migrate --dry-run` on a copy of real data.
- **Scope**: members only, like the rest of a group (membership checked in
  SQL). Read-only offline (no new entry in `offlineWrites`).
- Out for now: restoring a deleted entry, notifications (push, e-mail),
  changes to the group itself unless chosen in question 3.

```mermaid
flowchart LR
  F[Form / outbox / import / booking] --> S[ausgaben.Service]
  S -->|one transaction| C[(expense_changes + shares<br/>append-only)]
  S -->|same transaction| E[(expense_entries + shares)]
  C -. trigger: version must exist .-> E
  C --> D[diff of versions in Go]
  V[(expense_visits)] --> D
  D --> P[group page, group list,<br/>Änderungen, entry history]
```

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
