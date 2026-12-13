package ausgaben

import (
	"slices"
	"testing"
	"time"
)

func TestVisitNext(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	v := Visit{SeenAt: t0, OpenedAt: t0}
	v = v.Next(t0.Add(time.Hour)) // a new visit: what was there at the last opening is seen
	if !v.SeenAt.Equal(t0) || !v.OpenedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("new visit %+v", v)
	}
	v = v.Next(t0.Add(time.Hour + 20*time.Minute)) // same visit: marks stay
	if !v.SeenAt.Equal(t0) {
		t.Fatalf("same visit %+v", v)
	}
	v = v.Next(t0.Add(3 * time.Hour))
	if !v.SeenAt.Equal(t0.Add(time.Hour + 20*time.Minute)) {
		t.Fatalf("next visit %+v", v)
	}
}

func TestNewsOf(t *testing.T) {
	t.Parallel()
	seen := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	before, after := seen.Add(-time.Hour), seen.Add(time.Hour)
	e := Entry{ID: "e", Kind: Expense, Date: "2026-03-01", Description: "Kino", Category: "movies", Amount: 10_00, Currency: "EUR", PaidBy: "a",
		Shares: []Share{{"a", 5_00}, {"b", 5_00}}}
	v := func(a Action, by string, at time.Time, amount int64) EntryVersion {
		x := e
		x.Amount = amount
		return EntryVersion{Entry: x, Action: a, By: by, At: at}
	}
	for _, c := range []struct {
		name string
		vs   []EntryVersion
		mark Mark // "" = no news
	}{
		{"seen", []EntryVersion{v(Create, "b", before, 10_00)}, ""},
		{"own", []EntryVersion{v(Create, "a", after, 10_00)}, ""},
		{"new", []EntryVersion{v(Create, "b", after, 10_00)}, New},
		{"booked", []EntryVersion{v(Booked, "", after, 10_00)}, New},
		{"changed", []EntryVersion{v(Create, "a", before, 10_00), v(Update, "b", after, 12_00)}, Changed},
		{"changed back", []EntryVersion{v(Create, "a", before, 10_00), v(Update, "b", after, 12_00), v(Update, "b", after, 10_00)}, ""},
		{"changed, then own", []EntryVersion{v(Create, "a", before, 10_00), v(Update, "b", after, 12_00), v(Update, "a", after, 13_00)}, ""},
		{"new and deleted", []EntryVersion{v(Create, "b", after, 10_00), v(Delete, "b", after, 10_00)}, Deleted},
		{"baseline", []EntryVersion{v(Baseline, "b", before, 10_00), v(Delete, "b", after, 10_00)}, Deleted},
	} {
		n, ok := NewsOfEntry(c.vs, "a", seen)
		if (c.mark == "") == ok || n.Mark != c.mark {
			t.Errorf("%s: %v %v", c.name, ok, n.Mark)
		}
	}
	// What changed since the base the member saw, by everyone after it.
	n, _ := NewsOfEntry([]EntryVersion{v(Create, "a", before, 10_00), v(Update, "b", after, 12_00), v(Update, "c", after.Add(time.Minute), 14_00)}, "a", seen)
	if n.Old.Amount != 10_00 || n.Now.Amount != 14_00 || !slices.Equal(n.By, []string{"b", "c"}) || !n.At.Equal(after.Add(time.Minute)) {
		t.Errorf("diff base: %+v", n)
	}
	if eff := (News{Entries: []EntryNews{n}}).Effect("a"); eff["EUR"] != 4_00 { // a paid 14 instead of 10, the shares stayed
		t.Errorf("effect %v", eff)
	}

	// Recurring: bookings are no news; a change of Next only when someone changed it.
	r := Recurring{ID: "r", Description: "Strom", Category: "electricity", Amount: 80_00, Currency: "EUR", PaidBy: "b", Day: 28, Next: "2026-03-28"}
	rv := func(a Action, by string, at time.Time, amount int64, next string) RecurringVersion {
		x := r
		x.Amount, x.Next = amount, next
		return RecurringVersion{Recurring: x, Action: a, By: by, At: at}
	}
	if _, ok := NewsOfRecurring([]RecurringVersion{rv(Create, "b", before, 80_00, "2026-02-28"), rv(Booked, "", after, 80_00, "2026-03-28")}, "a", seen); ok {
		t.Error("booking is news")
	}
	rn, ok := NewsOfRecurring([]RecurringVersion{rv(Create, "b", before, 80_00, "2026-02-28"), rv(Booked, "", after, 80_00, "2026-03-28"),
		rv(Update, "b", after, 86_00, "2026-03-28")}, "a", seen)
	if !ok || rn.Mark != Changed || !slices.Equal(rn.Fields, []Field{FAmount}) {
		t.Errorf("recurring change: %+v", rn)
	}
	rn, _ = NewsOfRecurring([]RecurringVersion{rv(Create, "b", before, 80_00, "2026-03-28"), rv(Update, "b", after, 80_00, "2026-04-28")}, "a", seen)
	if !slices.Equal(rn.Fields, []Field{FNext}) {
		t.Errorf("next moved by hand: %+v", rn.Fields)
	}
	rn, _ = NewsOfRecurring([]RecurringVersion{rv(Create, "b", before, 80_00, "2026-03-28"), rv(Delete, "b", after, 80_00, "2026-03-28")}, "a", seen)
	if rn.Mark != Deleted {
		t.Errorf("ended: %+v", rn)
	}
}
