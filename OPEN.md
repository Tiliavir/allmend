# Open

## Offline first (ADR-20261213)

1. **Per-view table** in the ADR: accept as proposed, or change single views?
2. **Newer page arrives in the background:** (a) only a hint "Neuere Fassung
   – Aktualisieren"; (b) reload by itself as long as nothing was typed on the
   page, otherwise the hint. Proposal: (b).
3. **Keeping copies fresh:** (a) only when a page is opened (today); (b) on
   every app start, refresh all copies on this device in the background, one
   after another. Proposal: (b). (Periodic Background Sync exists only in
   Chromium, so it is not relied on.)
4. **Showing the age:** variants A/B/C (rendered in the PR).
5. **Entries in the outbox in lists:** (a) as today, counter in the header
   only; (b) the worker shows them on the matching list page as "noch nicht
   übertragen". Proposal: (a) now, (b) as an issue.
