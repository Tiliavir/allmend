package ausgaben

import (
	"context"
	"slices"
	"strings"

	"github.com/tiliavir/allmend/internal/account"
)

// The pages of a group as one member sees them: the group page, the archive
// and the group list. Each is built here in one place, so the rules of
// "Ausgeglichen", "Letzter Besuch" and "Änderung" meet in this package and
// the web layer only names people and writes German.

// Row is an entry as a list shows it, with what changed since the viewer's
// last visit (nil: nothing).
type Row struct {
	Entry
	News *EntryNews
}

// RecurringRow is a recurring expense as the group page shows it.
type RecurringRow struct {
	Recurring
	News *RecurringNews
}

// GroupQuery says how a member opens the group page.
type GroupQuery struct {
	Currency string // filter; "" = all. A currency the group has no entry in is ErrNotFound.
	Visit    bool   // the member opens the page: the visit moves on (Visit.Next)
}

// GroupView is the group page of one member.
type GroupView struct {
	Group      Group
	Currencies []string // of all entries, sorted
	Currency   string   // filter; "" = all
	Empty      bool     // no entries at all
	Balances   []Balance
	Transfers  []Transfer
	// Recurrings lists the running recurring expenses and those ended since
	// the last visit.
	Recurrings []RecurringRow
	// Rows are the open entries (after each currency's last settled point)
	// and the entries deleted since the last visit, newest first.
	Rows    []Row
	Settled []Settled
	Deleted int // deleted entries, kept in the archive
	// News is everything others changed since the last visit, in all
	// currencies; Elsewhere counts what of it the rows do not show.
	News      News
	Elsewhere Elsewhere
}

// Elsewhere counts changed entries the group page does not list.
type Elsewhere struct {
	Currencies map[string]int // in another currency than the filter
	Archived   int            // in the archive (settled)
}

// Open books due recurring expenses and builds the group page of a.
func (s *Service) Open(ctx context.Context, a account.Account, groupID string, q GroupQuery) (GroupView, error) {
	g, es, rs, err := s.load(ctx, a, groupID)
	if err != nil {
		return GroupView{}, err
	}
	v := GroupView{Group: g, Currencies: currencies(es), Currency: q.Currency, Empty: len(es) == 0}
	if q.Currency != "" && !slices.Contains(v.Currencies, q.Currency) {
		return GroupView{}, ErrNotFound
	}
	if v.News, err = s.newsOf(ctx, a, g.ID, q.Visit); err != nil {
		return v, err
	}
	deleted, err := s.Repo.Deleted(ctx, a.ID, g.ID)
	if err != nil {
		return v, err
	}
	v.Deleted = len(deleted)
	v.addBalances(Balances(g, es))
	v.addRecurrings(rs)
	v.addEntries(es)
	return v, nil
}

func (v *GroupView) addBalances(bs []Balance) {
	for _, b := range bs {
		if v.inCurrency(b.Currency) {
			v.Balances = append(v.Balances, b)
			v.Transfers = append(v.Transfers, Settle(b)...)
		}
	}
}

// addRecurrings lists rs with their news, and those ended since the last visit.
func (v *GroupView) addRecurrings(rs []Recurring) {
	for _, r := range rs {
		row := RecurringRow{Recurring: r}
		if n, ok := v.News.Recurring(r.ID); ok {
			row.News = &n
		}
		v.Recurrings = append(v.Recurrings, row)
	}
	for _, n := range v.News.Recurrings {
		if n.Mark == Deleted {
			v.Recurrings = append(v.Recurrings, RecurringRow{Recurring: n.Now, News: &n})
		}
	}
}

// addEntries lists the open entries, the settled points and counts the
// news the list does not show.
func (v *GroupView) addEntries(es []Entry) {
	open, settled := SplitSettled(es)
	isOpen := map[string]bool{}
	for _, e := range open {
		isOpen[e.ID] = true
		if v.inCurrency(e.Currency) {
			v.Rows = append(v.Rows, rowOf(e, v.News))
		}
	}
	v.addDeletedRows()
	v.Elsewhere = Elsewhere{Currencies: map[string]int{}}
	for _, n := range v.News.Entries {
		switch {
		case !v.inCurrency(n.Now.Currency):
			v.Elsewhere.Currencies[n.Now.Currency]++
		case n.Mark != Deleted && !isOpen[n.Now.ID]:
			v.Elsewhere.Archived++
		}
	}
	for _, st := range settled {
		if v.inCurrency(st.Currency) {
			v.Settled = append(v.Settled, st)
		}
	}
}

// addDeletedRows keeps entries deleted since the last visit in the list
// until then, at their date.
func (v *GroupView) addDeletedRows() {
	for _, n := range v.News.Entries {
		if n.Mark != Deleted || !v.inCurrency(n.Now.Currency) {
			continue
		}
		i := slices.IndexFunc(v.Rows, func(x Row) bool { return x.Date < n.Now.Date })
		if i < 0 {
			i = len(v.Rows)
		}
		v.Rows = slices.Insert(v.Rows, i, Row{Entry: n.Now, News: &n})
	}
}

// inCurrency reports whether the view shows currency c.
func (v GroupView) inCurrency(c string) bool { return v.Currency == "" || c == v.Currency }

// rowOf is e with its news in n.
func rowOf(e Entry, n News) Row {
	r := Row{Entry: e}
	if x, ok := n.Entry(e.ID); ok {
		r.News = &x
	}
	return r
}

// ArchiveQuery says which entries the archive lists.
type ArchiveQuery struct {
	Deleted  bool   // the deleted entries; otherwise the settled ones
	Currency string // "" = all; unknown → ErrNotFound
	Year     string // "2026"; "" = all; unknown → ErrNotFound
}

// ArchiveView is the archive of a group: settled or deleted entries.
type ArchiveView struct {
	Group       Group
	ShowDeleted bool
	Currencies  []string // of the listed kind of entries, sorted
	Currency    string
	Years       []string // of those in Currency, newest first
	Year        string
	Rows        []Row // deleted ones carry News with Mark Deleted, By and At
	HasSettled  bool  // there are settled entries
	Deleted     int   // number of deleted entries
}

// Archive books due recurring expenses and lists the settled entries
// (before each currency's last settled point) or the deleted ones (kept for
// good, read-only) of a's group. It is no visit.
func (s *Service) Archive(ctx context.Context, a account.Account, groupID string, q ArchiveQuery) (ArchiveView, error) {
	g, es, _, err := s.load(ctx, a, groupID)
	if err != nil {
		return ArchiveView{}, err
	}
	news, err := s.newsOf(ctx, a, g.ID, false)
	if err != nil {
		return ArchiveView{}, err
	}
	deleted, err := s.Repo.Deleted(ctx, a.ID, g.ID)
	if err != nil {
		return ArchiveView{}, err
	}
	done := settledRows(es, news)
	v := ArchiveView{Group: g, ShowDeleted: q.Deleted, HasSettled: len(done) > 0, Deleted: len(deleted)}
	if q.Deleted {
		done = deletedRows(deleted)
	}
	if err := v.show(done, q); err != nil {
		return ArchiveView{}, err
	}
	return v, nil
}

// settledRows are the entries before their currency's last settled point.
func settledRows(es []Entry, news News) []Row {
	open, _ := SplitSettled(es)
	isOpen := map[string]bool{}
	for _, e := range open {
		isOpen[e.ID] = true
	}
	var done []Row
	for _, e := range es {
		if !isOpen[e.ID] {
			done = append(done, rowOf(e, news))
		}
	}
	return done
}

// deletedRows shows deleted entries as their last version.
func deletedRows(deleted []EntryVersion) []Row {
	out := make([]Row, 0, len(deleted))
	for _, x := range deleted {
		out = append(out, Row{Entry: x.Entry, News: &EntryNews{Mark: Deleted, Now: x.Entry, By: []string{x.By}, At: x.At}})
	}
	return out
}

// show sets the filters of q (unknown values: ErrNotFound) and the rows
// that pass them.
func (v *ArchiveView) show(rows []Row, q ArchiveQuery) error {
	all := make([]Entry, len(rows))
	for i, r := range rows {
		all[i] = r.Entry
	}
	v.Currencies = currencies(all)
	if q.Currency != "" && !slices.Contains(v.Currencies, q.Currency) {
		return ErrNotFound
	}
	v.Currency = q.Currency
	inCurrency := func(r Row) bool { return q.Currency == "" || r.Currency == q.Currency }
	for _, r := range rows {
		if y := r.Date[:4]; inCurrency(r) && !slices.Contains(v.Years, y) {
			v.Years = append(v.Years, y)
		}
	}
	if q.Year != "" && !slices.Contains(v.Years, q.Year) {
		return ErrNotFound
	}
	v.Year = q.Year
	for _, r := range rows {
		if inCurrency(r) && (q.Year == "" || strings.HasPrefix(r.Date, q.Year)) {
			v.Rows = append(v.Rows, r)
		}
	}
	return nil
}

// GroupItem is a group in the list of a member's groups.
type GroupItem struct {
	Group
	News int // entries and recurring expenses others changed since the last visit
}

// Groups lists a's groups by name with what is new in each. It is no visit.
func (s *Service) Groups(ctx context.Context, a account.Account) ([]GroupItem, error) {
	gs, err := s.Repo.Groups(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	out := make([]GroupItem, 0, len(gs))
	for _, g := range gs {
		n, err := s.newsOf(ctx, a, g.ID, false)
		if err != nil {
			return nil, err
		}
		out = append(out, GroupItem{g, n.Len()})
	}
	return out, nil
}

// Load books due recurring expenses and returns a's group with its entries
// that are not deleted, newest first.
func (s *Service) Load(ctx context.Context, a account.Account, groupID string) (Group, []Entry, error) {
	g, es, _, err := s.load(ctx, a, groupID)
	return g, es, err
}

// load books due recurring expenses and loads a's group.
func (s *Service) load(ctx context.Context, a account.Account, groupID string) (Group, []Entry, []Recurring, error) {
	g, err := s.Repo.Group(ctx, a.ID, groupID)
	if err != nil {
		return g, nil, nil, err
	}
	if err := s.bookDue(ctx, a, g); err != nil {
		return g, nil, nil, err
	}
	es, err := s.Repo.Entries(ctx, a.ID, g.ID)
	if err != nil {
		return g, nil, nil, err
	}
	rs, err := s.Repo.Recurrings(ctx, a.ID, g.ID)
	return g, es, rs, err
}

// newsOf loads what is new for a in the group; with visit, a opens it now.
func (s *Service) newsOf(ctx context.Context, a account.Account, groupID string, visit bool) (News, error) {
	v, err := s.Visit(ctx, a, groupID, visit)
	if err != nil {
		return News{}, err
	}
	return s.News(ctx, a, groupID, v.SeenAt)
}

// currencies lists the currencies of es, sorted.
func currencies(es []Entry) []string {
	var out []string
	for _, e := range es {
		if !slices.Contains(out, e.Currency) {
			out = append(out, e.Currency)
		}
	}
	slices.Sort(out)
	return out
}

// ── single records and people ─────────────────────────

// Group loads one of a's groups.
func (s *Service) Group(ctx context.Context, a account.Account, groupID string) (Group, error) {
	return s.Repo.Group(ctx, a.ID, groupID)
}

// Entry loads an entry of a's group that is not deleted.
func (s *Service) Entry(ctx context.Context, a account.Account, groupID, entryID string) (Entry, error) {
	return s.Repo.Entry(ctx, a.ID, groupID, entryID)
}

// Recurring loads a running recurring expense of a's group.
func (s *Service) Recurring(ctx context.Context, a account.Account, groupID, id string) (Recurring, error) {
	return s.Repo.Recurring(ctx, a.ID, groupID, id)
}

// Currencies lists the currencies used in a's group so far, sorted.
func (s *Service) Currencies(ctx context.Context, a account.Account, groupID string) ([]string, error) {
	es, err := s.Repo.Entries(ctx, a.ID, groupID)
	return currencies(es), err
}

// Members loads the members of g, a's group, in its order; disabled
// accounts stay members.
func (s *Service) Members(ctx context.Context, a account.Account, g Group) ([]account.Account, error) {
	if !g.IsMember(a.ID) {
		return nil, ErrNotFound
	}
	out := make([]account.Account, 0, len(g.Members))
	for _, id := range g.Members {
		m, err := s.Accounts.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Candidates lists who a may add to g: active accounts with access to
// Ausgaben that are not members yet. For a new group (zero g), everyone
// but a.
func (s *Service) Candidates(ctx context.Context, a account.Account, g Group) ([]account.Account, error) {
	all, err := s.Accounts.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(c account.Account) bool {
		return c.ID == a.ID || g.IsMember(c.ID) || c.Status != account.Active || !c.Can(account.Ausgaben)
	}), nil
}
