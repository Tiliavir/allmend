package ausgaben

import (
	"maps"
	"slices"
	"time"
)

// Action is what a recorded change ("Änderung") did.
type Action string

// Actions.
const (
	Baseline Action = "baseline" // state when recording began; earlier edits have no old values
	Create   Action = "create"   // form, offline outbox or import
	Update   Action = "update"
	Delete   Action = "delete" // an entry deleted, a recurring expense ended
	Booked   Action = "book"   // done by a recurring expense, by no one
)

// EntryVersion is one recorded version of an entry: its state as written,
// for Delete the state it had when deleted.
type EntryVersion struct {
	Entry
	Action Action
	By     string // account; "" for Booked
	At     time.Time
}

// RecurringVersion is one recorded version of a recurring expense; for
// Delete the state it had when it ended.
type RecurringVersion struct {
	Recurring
	Action Action
	By     string // account; "" for Booked (a booking moved Next)
	At     time.Time
}

// ChangeRef is the who and when of one recorded change, enough to find
// what is new for a member.
type ChangeRef struct {
	ID        string // entry or recurring expense
	Recurring bool
	By        string
	At        time.Time
}

// Visit is a member's last visit of a group ("Letzter Besuch"). Changes
// after SeenAt by others are new; OpenedAt is the latest opening.
type Visit struct{ SeenAt, OpenedAt time.Time }

// VisitGap is the longest pause within one visit: openings closer than this
// belong to the same visit, so the marks stay while one reloads or adds
// something.
const VisitGap = 30 * time.Minute

// Next is the visit after opening the group at now.
func (v Visit) Next(now time.Time) Visit {
	if now.Sub(v.OpenedAt) > VisitGap {
		v.SeenAt = v.OpenedAt
	}
	v.OpenedAt = now
	return v
}

// Mark tells how something changed since the last visit.
type Mark string

// Marks.
const (
	New     Mark = "neu"
	Changed Mark = "geaendert"
	Deleted Mark = "geloescht" // entry deleted, recurring expense ended
)

// Field of an entry or recurring expense.
type Field string

// Fields in display order.
const (
	FKind        Field = "kind"
	FDate        Field = "date"
	FDescription Field = "description"
	FCategory    Field = "category"
	FAmount      Field = "amount"
	FCurrency    Field = "currency"
	FPaidBy      Field = "paid_by"
	FShares      Field = "shares"
	FDay         Field = "day"
	FNext        Field = "next"
)

// EntryNews is an entry others changed since the member last saw it.
type EntryNews struct {
	Mark   Mark
	Old    Entry     // the state the member saw last; zero for New
	Now    Entry     // current state; for Deleted the state when deleted
	Fields []Field   // what differs between Old and Now (Changed)
	By     []string  // who changed it since, in order; "" = booked automatically
	At     time.Time // latest change
}

// RecurringNews is a recurring expense others changed since the member
// last saw it. Bookings are no news (their entries are).
type RecurringNews struct {
	Mark   Mark
	Old    Recurring
	Now    Recurring
	Fields []Field
	By     []string
	At     time.Time
}

// News is everything others changed in a group since a member's visit.
type News struct {
	Since      time.Time
	Entries    []EntryNews     // latest change first
	Recurrings []RecurringNews // latest change first
}

// Len counts the changed entries and recurring expenses.
func (n News) Len() int { return len(n.Entries) + len(n.Recurrings) }

// Entry returns the news of entry id.
func (n News) Entry(id string) (EntryNews, bool) {
	for _, x := range n.Entries {
		if x.Now.ID == id {
			return x, true
		}
	}
	return EntryNews{}, false
}

// Recurring returns the news of recurring expense id.
func (n News) Recurring(id string) (RecurringNews, bool) {
	for _, x := range n.Recurrings {
		if x.Now.ID == id {
			return x, true
		}
	}
	return RecurringNews{}, false
}

// Effect is what the news changed in member's balance, per currency
// (zero effects left out).
func (n News) Effect(member string) map[string]int64 {
	out := map[string]int64{}
	for _, x := range n.Entries {
		if x.Mark != New {
			out[x.Old.Currency] -= netOf(x.Old, member)
		}
		if x.Mark != Deleted {
			out[x.Now.Currency] += netOf(x.Now, member)
		}
	}
	maps.DeleteFunc(out, func(_ string, v int64) bool { return v == 0 })
	return out
}

// netOf is what e adds to member's balance (see Balances).
func netOf(e Entry, member string) int64 {
	if e.PaidBy == "" {
		return 0
	}
	var n int64
	if e.PaidBy == member {
		n = e.Amount
	}
	return n - e.ShareOf(member)
}

// EntryFields lists the fields that differ between a and b.
func EntryFields(a, b Entry) []Field {
	var out []Field
	add := func(differ bool, f Field) {
		if differ {
			out = append(out, f)
		}
	}
	add(a.Kind != b.Kind, FKind)
	add(a.Date != b.Date, FDate)
	add(a.Description != b.Description, FDescription)
	add(a.Category != b.Category, FCategory)
	add(a.Amount != b.Amount, FAmount)
	add(a.Currency != b.Currency, FCurrency)
	add(a.PaidBy != b.PaidBy, FPaidBy)
	add(!sameShares(a.Shares, b.Shares), FShares)
	return out
}

// RecurringFields lists the fields that differ between a and b.
func RecurringFields(a, b Recurring) []Field {
	var out []Field
	add := func(differ bool, f Field) {
		if differ {
			out = append(out, f)
		}
	}
	add(a.Description != b.Description, FDescription)
	add(a.Category != b.Category, FCategory)
	add(a.Amount != b.Amount, FAmount)
	add(a.Currency != b.Currency, FCurrency)
	add(a.PaidBy != b.PaidBy, FPaidBy)
	add(!sameShares(a.Shares, b.Shares), FShares)
	add(a.Day != b.Day, FDay)
	add(a.Next != b.Next, FNext)
	return out
}

func sameShares(a, b []Share) bool {
	m := map[string]int64{}
	for _, s := range a {
		if s.Amount != 0 {
			m[s.AccountID] += s.Amount
		}
	}
	for _, s := range b {
		if s.Amount != 0 {
			m[s.AccountID] -= s.Amount
		}
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}

// seenUpTo is the index of the last version member has seen: recorded
// before seen, or written by member. -1: none.
func seenUpTo(n int, at func(int) time.Time, by func(int) string, member string, seen time.Time) int {
	base := -1
	for i := range n {
		if !at(i).After(seen) || by(i) == member {
			base = i
		}
	}
	return base
}

func appendBy(out []string, by string) []string {
	if !slices.Contains(out, by) {
		out = append(out, by)
	}
	return out
}

// NewsOfEntry is what changed in one entry (vs: all its versions, oldest
// first) for member since seen; false if nothing.
func NewsOfEntry(vs []EntryVersion, member string, seen time.Time) (EntryNews, bool) {
	base := seenUpTo(len(vs), func(i int) time.Time { return vs[i].At }, func(i int) string { return vs[i].By }, member, seen)
	if len(vs) == 0 || base == len(vs)-1 {
		return EntryNews{}, false
	}
	cur := vs[len(vs)-1]
	n := EntryNews{Now: cur.Entry, At: cur.At}
	for _, v := range vs[base+1:] {
		n.By = appendBy(n.By, v.By)
	}
	if base >= 0 {
		n.Old = vs[base].Entry
	}
	switch {
	case cur.Action == Delete:
		n.Mark = Deleted
	case base < 0:
		n.Mark = New
	default:
		n.Mark = Changed
		if n.Fields = EntryFields(n.Old, n.Now); len(n.Fields) == 0 {
			return EntryNews{}, false // changed and changed back
		}
	}
	return n, true
}

// NewsOfRecurring is what changed in one recurring expense (vs: all its
// versions, oldest first) for member since seen. Bookings only move Next
// and are no news.
func NewsOfRecurring(vs []RecurringVersion, member string, seen time.Time) (RecurringNews, bool) {
	var own []int // indexes of versions that are not bookings
	for i, v := range vs {
		if v.Action != Booked {
			own = append(own, i)
		}
	}
	base := seenUpTo(len(own), func(i int) time.Time { return vs[own[i]].At }, func(i int) string { return vs[own[i]].By }, member, seen)
	if len(own) == 0 || base == len(own)-1 {
		return RecurringNews{}, false
	}
	cur := vs[len(vs)-1]
	last := vs[own[len(own)-1]]
	n := RecurringNews{Now: cur.Recurring, At: last.At}
	var nextMoved bool
	n.By, nextMoved = recurringBy(vs, own[base+1:])
	if base >= 0 {
		n.Old = vs[own[base]].Recurring
	}
	switch {
	case cur.Action == Delete:
		n.Mark = Deleted
	case base < 0:
		n.Mark = New
	default:
		n.Mark = Changed
		if n.Fields = recurringFields(n.Old, last.Recurring, nextMoved); len(n.Fields) == 0 {
			return RecurringNews{}, false
		}
	}
	return n, true
}

// recurringBy are the authors of the versions at idx and whether one of
// them moved Next by hand (bookings move it too, but are no news).
func recurringBy(vs []RecurringVersion, idx []int) (by []string, nextMoved bool) {
	for _, i := range idx {
		by = appendBy(by, vs[i].By)
		if i > 0 && vs[i].Action == Update && vs[i].Next != vs[i-1].Next {
			nextMoved = true
		}
	}
	return by, nextMoved
}

// recurringFields are the changed fields; Next only if moved by hand.
func recurringFields(old, now Recurring, nextMoved bool) []Field {
	var out []Field
	for _, f := range RecurringFields(old, now) {
		if f != FNext || nextMoved {
			out = append(out, f)
		}
	}
	return out
}
