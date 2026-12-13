# Open

## Ausgaben: changes since the last visit ([ADR](docs/arc42/adr/ADR-20261213-ausgaben-changes.md))

Decided 2026-12-13: 1A, 2A, 3abc, 4 yes, 5B, 6 yes, 7A.

8. **Remove deleted entries once every member has seen the deletion?**
   (asked by Markus) 8A no, they stay under "Gelöschte" for good · 8B they
   drop out of the "Gelöschte" list, the database keeps them · 8C they are
   erased with their history (exception to append-only and no data loss).
   Depends on the goal: tidiness, privacy, or something else.
