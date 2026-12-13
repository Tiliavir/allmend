# Open

## Ausgaben: changes since the last visit ([ADR](docs/arc42/adr/ADR-20261213-ausgaben-changes.md))

Prototype (rendered from the demo pages, mobile and desktop): shared in the
PR conversation.

1. **Where are the changes shown?**
   1A marked rows in the entry list, old value below, deleted rows struck
   through · 1B a box above the balance with every change and your balance
   before → after · 1C one line on top (count, effect on your balance),
   small marks in the list and an own page "Änderungen" with everything,
   deleted and archived entries included. Proposal: 1C.
2. **When is a change seen?**
   2A automatically when the group is opened; marks stay during the visit
   and go at the next visit after at least 30 minutes · 2B only with a
   button "Gesehen". Proposal: 2A (30 minutes is an assumption).
3. **What counts as a change?** a entries created, edited, deleted
   (always) · b monthly bookings · c recurring expense created, changed,
   ended · d group renamed, member added. Proposal: a, b, c.
4. **History on the entry page** (every version of one entry)? Proposal: yes.
