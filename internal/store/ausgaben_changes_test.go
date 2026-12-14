package store_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
	"github.com/tiliavir/allmend/internal/db"
	"github.com/tiliavir/allmend/internal/migrations"
	"github.com/tiliavir/allmend/internal/store"
)

// TestAusgabenNews: what others changed since the last visit, and nothing
// that one did oneself.
func TestAusgabenNews(t *testing.T) {
	t.Parallel()
	s, svc, acc := ausgabenSetup(t)
	c := &newsCase{s: s, svc: svc, ctx: context.Background(), acc: acc, anna: acc["anna"], ben: acc["ben"],
		clock: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)}
	svc.Now = func() time.Time { return c.clock }
	c.start(t)
	c.firstVisit(t)
	c.benChanges(t)
	c.secondVisit(t)
	c.seenOnNextVisit(t)
	c.booking(t)
	c.history(t)
	c.strangersAndStale(t)
}

// newsCase is the setting of TestAusgabenNews: Anna and Ben share a group;
// the service runs on a clock the test moves.
type newsCase struct {
	s               *store.Store
	svc             *ausgaben.Service
	ctx             context.Context
	acc             map[string]account.Account
	anna, ben       account.Account
	clock           time.Time
	g               ausgaben.Group
	kino, tank, own ausgaben.Entry
	rec             ausgaben.Recurring
}

func (c *newsCase) tick(d time.Duration) { c.clock = c.clock.Add(d) }

func (c *newsCase) expense(who, desc string, amount int64) ausgaben.Entry {
	return ausgaben.Entry{GroupID: c.g.ID, Kind: ausgaben.Expense, Date: "2026-03-01", Description: desc, Category: "groceries",
		Amount: amount, Currency: "EUR", PaidBy: who, Shares: ausgaben.Equal(c.g, amount, who, c.g.Members)}
}

// news is what is new for Anna on a visit (open: she opens the group now).
func (c *newsCase) news(t *testing.T, open bool) (ausgaben.Visit, ausgaben.News) {
	t.Helper()
	v, err := c.svc.Visit(c.ctx, c.anna, c.g.ID, open)
	if err != nil {
		t.Fatal(err)
	}
	n, err := c.svc.News(c.ctx, c.anna, c.g.ID, v.SeenAt)
	if err != nil {
		t.Fatal(err)
	}
	return v, n
}

// start: Anna creates the group with two entries, Ben a recurring expense.
func (c *newsCase) start(t *testing.T) {
	t.Helper()
	var err error
	if c.g, err = c.svc.CreateGroup(c.ctx, c.anna, "Haushalt", []string{c.ben.ID}); err != nil {
		t.Fatal(err)
	}
	c.tick(time.Minute)
	if c.kino, err = c.svc.SaveEntry(c.ctx, c.anna, c.expense(c.anna.ID, "Kino", 45_45)); err != nil {
		t.Fatal(err)
	}
	if c.tank, err = c.svc.SaveEntry(c.ctx, c.anna, c.expense(c.anna.ID, "Tankstelle", 62_00)); err != nil {
		t.Fatal(err)
	}
	c.rec, err = c.svc.SaveRecurring(c.ctx, c.ben, ausgaben.Recurring{GroupID: c.g.ID, Description: "Strom", Category: "electricity", Amount: 79_00, Currency: "EUR",
		PaidBy: c.ben.ID, Shares: ausgaben.Equal(c.g, 79_00, c.ben.ID, c.g.Members), Day: 28, Next: "2026-03-28"})
	if err != nil {
		t.Fatal(err)
	}
}

// firstVisit: Ben's recurring expense is new to Anna, her own entries are not.
func (c *newsCase) firstVisit(t *testing.T) {
	t.Helper()
	c.tick(time.Hour)
	if _, n := c.news(t, true); len(n.Entries) != 0 || len(n.Recurrings) != 1 || n.Recurrings[0].Mark != ausgaben.New {
		t.Fatalf("first visit: %+v", n)
	}
}

// benChanges: an hour later Ben adds, changes and deletes; Anna changes one herself.
func (c *newsCase) benChanges(t *testing.T) {
	t.Helper()
	c.tick(time.Hour)
	var err error
	if _, err = c.svc.SaveEntry(c.ctx, c.ben, c.expense(c.ben.ID, "Coop", 84_30)); err != nil {
		t.Fatal(err)
	}
	c.kino.Amount, c.kino.Shares = 54_45, ausgaben.Equal(c.g, 54_45, c.anna.ID, c.g.Members)
	if c.kino, err = c.svc.SaveEntry(c.ctx, c.ben, c.kino); err != nil {
		t.Fatal(err)
	}
	if err := c.svc.DeleteEntry(c.ctx, c.ben, c.g.ID, c.tank.ID, c.tank.Version); err != nil {
		t.Fatal(err)
	}
	c.rec.Amount, c.rec.Shares = 86_00, ausgaben.Equal(c.g, 86_00, c.ben.ID, c.g.Members)
	if c.rec, err = c.svc.SaveRecurring(c.ctx, c.ben, c.rec); err != nil {
		t.Fatal(err)
	}
	if c.own, err = c.svc.SaveEntry(c.ctx, c.anna, c.expense(c.anna.ID, "Markt", 10_00)); err != nil {
		t.Fatal(err)
	}
}

// secondVisit: Anna's next visit shows Ben's changes; reloading within it
// keeps them. Ben sees nothing of his own, but Anna's entry.
func (c *newsCase) secondVisit(t *testing.T) {
	t.Helper()
	c.tick(time.Hour)
	v, _ := c.news(t, true)
	c.tick(10 * time.Minute)
	v2, n := c.news(t, true)
	if !v2.SeenAt.Equal(v.SeenAt) {
		t.Fatalf("same visit moved seen: %v → %v", v.SeenAt, v2.SeenAt)
	}
	c.checkMarks(t, n)
	if x, _ := n.Entry(c.kino.ID); x.Old.Amount != 45_45 || x.Now.Amount != 54_45 || !slices.Equal(x.Fields, []ausgaben.Field{ausgaben.FAmount, ausgaben.FShares}) {
		t.Errorf("kino diff: %+v", x)
	}
	if _, ok := n.Entry(c.own.ID); ok {
		t.Error("own entry marked")
	}
	if len(n.Recurrings) != 1 || n.Recurrings[0].Mark != ausgaben.Changed || !slices.Equal(n.Recurrings[0].Fields, []ausgaben.Field{ausgaben.FAmount, ausgaben.FShares}) {
		t.Errorf("recurring: %+v", n.Recurrings)
	}
	// Coop −42,15; Kino: Anna gets 27,23 instead of 22,73 back (+4,50); Tankstelle no longer +31,00.
	if eff := n.Effect(c.anna.ID); eff["EUR"] != -42_15+4_50-31_00 || len(eff) != 1 {
		t.Errorf("effect %v", eff)
	}
	vb, _ := c.svc.Visit(c.ctx, c.ben, c.g.ID, false)
	nb, _ := c.svc.News(c.ctx, c.ben, c.g.ID, vb.SeenAt)
	if len(nb.Entries) != 1 || nb.Entries[0].Now.ID != c.own.ID || len(nb.Recurrings) != 0 { // Markt; he changed Kino and Tankstelle last
		t.Errorf("ben: %d entries %d recurring", len(nb.Entries), len(nb.Recurrings))
	}
}

// checkMarks: Ben added Coop, changed Kino and deleted Tankstelle.
func (c *newsCase) checkMarks(t *testing.T, n ausgaben.News) {
	t.Helper()
	marks := map[string]ausgaben.Mark{}
	for _, x := range n.Entries {
		marks[x.Now.Description] = x.Mark
		if !slices.Equal(x.By, []string{c.ben.ID}) {
			t.Errorf("%s by %v", x.Now.Description, x.By)
		}
	}
	if len(marks) != 3 || marks["Coop"] != ausgaben.New || marks["Kino"] != ausgaben.Changed || marks["Tankstelle"] != ausgaben.Deleted {
		t.Fatalf("marks %v", marks)
	}
}

// seenOnNextVisit: the next visit has seen it all.
func (c *newsCase) seenOnNextVisit(t *testing.T) {
	t.Helper()
	c.tick(2 * time.Hour)
	if _, n := c.news(t, true); n.Len() != 0 {
		t.Errorf("after the next visit: %+v", n)
	}
}

// booking: a booking is news as its entries (automatically), not as a
// change of the recurring expense.
func (c *newsCase) booking(t *testing.T) {
	t.Helper()
	c.clock = time.Date(2026, 3, 29, 9, 0, 0, 0, time.UTC)
	if _, err := c.svc.Open(c.ctx, c.ben, c.g.ID, ausgaben.GroupQuery{}); err != nil {
		t.Fatal(err)
	}
	c.tick(time.Hour)
	_, n := c.news(t, true)
	if len(n.Entries) != 1 || n.Entries[0].Mark != ausgaben.New || !slices.Equal(n.Entries[0].By, []string{""}) || len(n.Recurrings) != 0 {
		t.Errorf("booking: %+v", n)
	}
}

// history of an entry, deleted ones included; the deleted list; ending a
// recurring expense is recorded, its booked entries stay unchanged.
func (c *newsCase) history(t *testing.T) {
	t.Helper()
	h, err := c.svc.EntryHistory(c.ctx, c.anna, c.g.ID, c.tank.ID)
	if err != nil || len(h) != 2 || h[0].Action != ausgaben.Create || h[1].Action != ausgaben.Delete || h[1].By != c.ben.ID || h[1].Amount != 62_00 || len(h[1].Shares) != 2 {
		t.Fatalf("history %+v %v", h, err)
	}
	if del, err := c.s.Ausgaben().Deleted(c.ctx, c.anna.ID, c.g.ID); err != nil || len(del) != 1 || del[0].ID != c.tank.ID {
		t.Errorf("deleted %+v %v", del, err)
	}
	if err := c.svc.DeleteRecurring(c.ctx, c.ben, c.g.ID, c.rec.ID, c.rec.Version+1); err != nil {
		t.Fatal(err)
	}
	rv, err := c.s.Ausgaben().RecurringVersions(c.ctx, c.anna.ID, c.g.ID, []string{c.rec.ID})
	if err != nil || rv[len(rv)-1].Action != ausgaben.Delete || rv[len(rv)-1].By != c.ben.ID {
		t.Errorf("ended: %+v %v", rv, err)
	}
}

// strangersAndStale: others see nothing of a group they are not in; a stale
// write is a conflict, not a duplicate version.
func (c *newsCase) strangersAndStale(t *testing.T) {
	t.Helper()
	if _, err := c.svc.Visit(c.ctx, c.acc["kim"], c.g.ID, false); !errors.Is(err, ausgaben.ErrNotFound) {
		t.Errorf("kim visit: %v", err)
	}
	if _, err := c.s.Ausgaben().Changes(c.ctx, c.acc["kim"].ID, c.g.ID); !errors.Is(err, ausgaben.ErrNotFound) {
		t.Errorf("kim changes: %v", err)
	}
	stale := c.kino
	stale.Version--
	if _, err := c.svc.SaveEntry(c.ctx, c.anna, stale); !errors.Is(err, ausgaben.ErrConflict) {
		t.Errorf("stale save: %v", err)
	}
}

// TestExpenseChangesMigration: v16 records a baseline of everything and a
// visit per member; afterwards nothing changes unrecorded.
func TestExpenseChangesMigration(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()
	d, err := db.Open(ctx, dir+"/allmend.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	opt := db.Options{BackupDir: dir + "/backup"}
	all := migrations.All()
	if _, err := db.Migrate(ctx, d, all[:15], opt); err != nil {
		t.Fatal(err)
	}
	ts := "2026-01-01T00:00:00Z"
	for _, q := range []string{
		`INSERT INTO accounts (id, email, status, created_at, updated_at) VALUES ('a','a@example.org','active','` + ts + `','` + ts + `'), ('b','b@example.org','active','` + ts + `','` + ts + `')`,
		`INSERT INTO expense_groups (id, name, created_by, created_at, updated_at) VALUES ('g','G','a','` + ts + `','` + ts + `')`,
		`INSERT INTO expense_members (group_id, account_id, position) VALUES ('g','a',0), ('g','b',1)`,
		`INSERT INTO expense_recurring (id, group_id, description, category, amount, currency, paid_by, day, next_date, version, created_by, created_at, updated_at)
		 VALUES ('r','g','Strom','electricity',100,'EUR','a',1,'2026-02-01',3,'a','` + ts + `','2026-01-05T00:00:00Z')`,
		`INSERT INTO expense_recurring_shares (recurring_id, group_id, account_id, amount) VALUES ('r','g','a',50), ('r','g','b',50)`,
		`INSERT INTO expense_entries (id, group_id, kind, date, description, category, amount, currency, paid_by, recurring_id, version, created_by, created_at, updated_by, updated_at)
		 VALUES ('e','g','ausgabe','2026-01-02','Markt','groceries',100,'EUR','a','r',2,'a','` + ts + `','b','2026-01-03T00:00:00Z')`,
		`INSERT INTO expense_shares (entry_id, group_id, account_id, amount) VALUES ('e','g','a',50), ('e','g','b',50)`,
		`INSERT INTO expense_entries (id, group_id, kind, date, description, category, amount, currency, paid_by, version, created_by, created_at, updated_by, updated_at, deleted_at, deleted_by)
		 VALUES ('x','g','zahlung','2026-01-02','','',70,'EUR','b',2,'b','` + ts + `','b','` + ts + `','2026-01-04T00:00:00Z','a')`,
		`INSERT INTO expense_shares (entry_id, group_id, account_id, amount) VALUES ('x','g','a',70)`,
	} {
		if _, err := d.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := db.Migrate(ctx, d, all, opt); err != nil {
		t.Fatal(err)
	}
	if got := strs(t, d, `SELECT entry_id || ' v' || version || ' ' || action || ' ' || account_id || ' ' || at FROM expense_changes ORDER BY entry_id`); !slices.Equal(got,
		[]string{"e v2 baseline b 2026-01-03T00:00:00Z", "x v2 baseline a 2026-01-04T00:00:00Z"}) {
		t.Errorf("entry baselines %v", got)
	}
	if got := strs(t, d, `SELECT entry_id || ' v' || version || ' ' || account_id || '=' || amount FROM expense_change_shares ORDER BY 1`); !slices.Equal(got,
		[]string{"e v2 a=50", "e v2 b=50", "x v2 a=70"}) {
		t.Errorf("share baselines %v", got)
	}
	if got := strs(t, d, `SELECT recurring_id || ' v' || version || ' ' || action || ' ' || (SELECT count(*) FROM expense_recurring_change_shares) FROM expense_recurring_changes`); !slices.Equal(got,
		[]string{"r v3 baseline 2"}) {
		t.Errorf("recurring baselines %v", got)
	}
	if got := strs(t, d, `SELECT account_id || ' ' || (seen_at = opened_at) FROM expense_visits ORDER BY 1`); !slices.Equal(got, []string{"a 1", "b 1"}) {
		t.Errorf("visits %v", got)
	}
	refused := func(name, q, msg string) {
		t.Helper()
		if _, err := d.ExecContext(ctx, q); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%s: not refused (%v)", name, err)
		}
	}
	refused("unrecorded update", `UPDATE expense_entries SET amount = 200, version = 3 WHERE id = 'e'`, "change not recorded")
	refused("unrecorded insert", `INSERT INTO expense_entries (id, group_id, kind, date, description, category, amount, currency, paid_by, version, created_by, created_at, updated_by, updated_at)
		 VALUES ('n','g','ausgabe','2026-01-02','x','groceries',100,'EUR','a',1,'a','`+ts+`','a','`+ts+`')`, "change not recorded")
	refused("unrecorded end", `DELETE FROM expense_recurring WHERE id = 'r'`, "end not recorded")
	refused("rewrite history", `UPDATE expense_changes SET amount = 1`, "append-only")
	refused("delete history", `DELETE FROM expense_change_shares`, "append-only")
	refused("delete recurring history", `DELETE FROM expense_recurring_changes`, "append-only")
	// A recorded end passes, and clearing recurring_id in its entries is no change of them.
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`INSERT INTO expense_recurring_changes (recurring_id, version, group_id, action, account_id, at, description, category, amount, currency, paid_by, day, next_date)
		 VALUES ('r',4,'g','delete','b','2026-01-06T00:00:00Z','Strom','electricity',100,'EUR','a',1,'2026-02-01')`,
		`DELETE FROM expense_recurring WHERE id = 'r'`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var rec sql.NullString
	if err := d.QueryRowContext(ctx, `SELECT recurring_id FROM expense_entries WHERE id = 'e'`).Scan(&rec); err != nil || rec.Valid {
		t.Errorf("booked entry keeps %v (%v)", rec, err)
	}
}

// TestAusgabenGroupView: the group page, the archive and the group list as
// one member sees them after the others changed things.
func TestAusgabenGroupView(t *testing.T) {
	t.Parallel()
	_, svc, acc := ausgabenSetup(t)
	ctx := context.Background()
	anna, ben := acc["anna"], acc["ben"]
	clock := time.Date(2026, 3, 15, 8, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return clock }
	g, err := svc.CreateGroup(ctx, anna, "Haushalt", []string{ben.ID})
	if err != nil {
		t.Fatal(err)
	}
	save := func(who account.Account, e ausgaben.Entry) ausgaben.Entry { return saveIn(t, svc, g, who, e) }
	markt := save(anna, ausgaben.Entry{Date: "2026-03-01", Description: "Markt", Amount: 20_00, Currency: "EUR", PaidBy: anna.ID})
	save(ben, ausgaben.Entry{Kind: ausgaben.Payment, Date: "2026-03-02", Description: "Ausgleich", Amount: 10_00, Currency: "EUR", PaidBy: ben.ID,
		Shares: []ausgaben.Share{{AccountID: anna.ID, Amount: 10_00}}}) // EUR settled up to here
	ski := save(ben, ausgaben.Entry{Date: "2026-03-03", Description: "Skipass", Amount: 50_00, Currency: "CHF", PaidBy: ben.ID})
	save(anna, ausgaben.Entry{Date: "2026-03-05", Description: "Kino", Amount: 30_00, Currency: "EUR", PaidBy: anna.ID})
	brot := save(anna, ausgaben.Entry{Date: "2026-03-06", Description: "Brot", Amount: 4_00, Currency: "EUR", PaidBy: anna.ID})

	clock = clock.Add(time.Hour)
	if _, err := svc.Open(ctx, anna, g.ID, ausgaben.GroupQuery{Visit: true}); err != nil {
		t.Fatal(err)
	}
	// Ben, an hour later: a new entry, one deleted, one changed in the archive, one in CHF.
	clock = clock.Add(time.Hour)
	save(ben, ausgaben.Entry{Date: "2026-03-08", Description: "Coop", Amount: 8_00, Currency: "EUR", PaidBy: ben.ID})
	if err := svc.DeleteEntry(ctx, ben, g.ID, brot.ID, brot.Version); err != nil {
		t.Fatal(err)
	}
	markt.Description = "Wochenmarkt"
	save(ben, markt)
	ski.Amount, ski.Shares = 60_00, ausgaben.Equal(g, 60_00, ben.ID, g.Members)
	save(ben, ski)

	items, err := svc.Groups(ctx, anna)
	if err != nil || len(items) != 1 || items[0].News != 4 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if items, _ := svc.Groups(ctx, ben); items[0].News != 0 {
		t.Errorf("ben's own changes counted: %d", items[0].News)
	}

	clock = clock.Add(time.Hour)
	v, err := svc.Open(ctx, anna, g.ID, ausgaben.GroupQuery{Currency: "EUR", Visit: true})
	if err != nil {
		t.Fatal(err)
	}
	checkGroupView(t, v)
	if _, err := svc.Open(ctx, anna, g.ID, ausgaben.GroupQuery{Currency: "USD"}); !errors.Is(err, ausgaben.ErrNotFound) {
		t.Errorf("unknown currency: %v", err)
	}
	checkArchive(t, svc, anna, g, brot.ID, ben.ID)
	if _, err := svc.Open(ctx, acc["kim"], g.ID, ausgaben.GroupQuery{}); !errors.Is(err, ausgaben.ErrNotFound) {
		t.Errorf("kim opens: %v", err)
	}
}

// saveIn saves e in g as who; without a kind it is an equally shared expense.
func saveIn(t *testing.T, svc *ausgaben.Service, g ausgaben.Group, who account.Account, e ausgaben.Entry) ausgaben.Entry {
	t.Helper()
	e.GroupID = g.ID
	if e.Kind == "" {
		e.Kind, e.Category, e.Shares = ausgaben.Expense, "groceries", ausgaben.Equal(g, e.Amount, e.PaidBy, g.Members)
	}
	saved, err := svc.SaveEntry(context.Background(), who, e)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

// rowsOf lists the rows as "description[:mark]".
func rowsOf(v ausgaben.GroupView) string {
	var rows []string
	for _, r := range v.Rows {
		mark := ""
		if r.News != nil {
			mark = ":" + string(r.News.Mark)
		}
		rows = append(rows, r.Description+mark)
	}
	return strings.Join(rows, ", ")
}

// checkGroupView: Anna's EUR view after Ben's changes.
func checkGroupView(t *testing.T, v ausgaben.GroupView) {
	t.Helper()
	if got := rowsOf(v); got != "Coop:neu, Brot:geloescht, Kino" {
		t.Errorf("rows: %s", got)
	}
	if !slices.Equal(v.Currencies, []string{"CHF", "EUR"}) || len(v.Balances) != 1 || v.Balances[0].Currency != "EUR" || v.Deleted != 1 {
		t.Errorf("currencies %v balances %+v deleted %d", v.Currencies, v.Balances, v.Deleted)
	}
	if v.Elsewhere.Currencies["CHF"] != 1 || len(v.Elsewhere.Currencies) != 1 || v.Elsewhere.Archived != 1 || v.News.Len() != 4 {
		t.Errorf("elsewhere %+v, news %d", v.Elsewhere, v.News.Len())
	}
	if len(v.Settled) != 1 || v.Settled[0].Currency != "EUR" {
		t.Errorf("settled %+v", v.Settled)
	}
}

// checkArchive: the settled entries with their marks, the deleted one, and
// unknown filters.
func checkArchive(t *testing.T, svc *ausgaben.Service, anna account.Account, g ausgaben.Group, brotID, benID string) {
	t.Helper()
	ctx := context.Background()
	a, err := svc.Archive(ctx, anna, g.ID, ausgaben.ArchiveQuery{Currency: "EUR", Year: "2026"})
	if err != nil || len(a.Rows) != 2 || a.Rows[1].Description != "Wochenmarkt" || a.Rows[1].News == nil || a.Rows[1].News.Mark != ausgaben.Changed || a.Rows[0].News != nil {
		t.Fatalf("archive: %+v %v", a.Rows, err)
	}
	if !a.HasSettled || a.Deleted != 1 || !slices.Equal(a.Years, []string{"2026"}) {
		t.Errorf("archive: %+v", a)
	}
	d, err := svc.Archive(ctx, anna, g.ID, ausgaben.ArchiveQuery{Deleted: true})
	if err != nil || len(d.Rows) != 1 || d.Rows[0].ID != brotID || !slices.Equal(d.Rows[0].News.By, []string{benID}) || !d.HasSettled {
		t.Fatalf("deleted: %+v %v", d.Rows, err)
	}
	for _, q := range []ausgaben.ArchiveQuery{{Year: "1999"}, {Currency: "CHF"}, {Deleted: true, Currency: "CHF"}} {
		if _, err := svc.Archive(ctx, anna, g.ID, q); !errors.Is(err, ausgaben.ErrNotFound) {
			t.Errorf("%+v: %v", q, err)
		}
	}
}
