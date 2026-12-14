package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
	"github.com/tiliavir/allmend/internal/finanzen"
	"github.com/tiliavir/allmend/internal/store"
	"github.com/tiliavir/allmend/internal/velo"
)

// Rules that used to live in handlers, now at the service interface (ADR
// services-only).

// TestEditsStayOnTheirParent: an edit keeps what the form must not change –
// the security of a transaction or dividend, the archive state of a
// security, the bike of a repair, the day of a recurring expense.
func TestEditsStayOnTheirParent(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	ctx := context.Background()
	now := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)
	anna := account.Account{ID: "anna", Email: "anna@example.org", IsAdmin: true, Status: account.Active, Theme: account.ThemeAuto,
		Modules: []account.Module{account.Finanzen, account.Velo}, CreatedAt: now, UpdatedAt: now}
	if err := s.Accounts().Insert(ctx, anna); err != nil {
		t.Fatal(err)
	}
	editsStayFinanzen(t, s, anna, now)
	editsStayVelo(t, s, anna, now)
	recurringKeepsItsDay(t)
}

func saveETF(t *testing.T, fin *finanzen.Service, anna account.Account, name string) finanzen.Security {
	t.Helper()
	x, err := fin.SaveSecurity(context.Background(), anna, finanzen.Security{Name: name, Kind: finanzen.ETF, Currency: "EUR"})
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// editsStayFinanzen: an edit keeps the archive state, a transaction or
// dividend stays on its security; a new year takes the last currency.
func editsStayFinanzen(t *testing.T, s *store.Store, anna account.Account, now time.Time) {
	t.Helper()
	ctx := context.Background()
	fin := &finanzen.Service{Repo: s.Finanzen(), Market: s.Finanzen(), Base: "EUR", Now: func() time.Time { return now }}
	a, b := saveETF(t, fin, anna, "A"), saveETF(t, fin, anna, "B")
	if err := fin.SetArchived(ctx, anna, a.ID, true, "2026-03-15"); err != nil {
		t.Fatal(err)
	}
	a, _ = fin.Security(ctx, anna, a.ID)
	a.Name = "A neu"
	if a, err := fin.SaveSecurity(ctx, anna, finanzen.Security{ID: a.ID, Version: a.Version, Name: a.Name, Kind: a.Kind, Currency: a.Currency}); err != nil || !a.Archived || a.ArchivedAt != "2026-03-15" {
		t.Errorf("archive state lost on edit: %+v %v", a, err)
	}
	tx, err := fin.SaveTransaction(ctx, anna, finanzen.Transaction{SecurityID: b.ID, Date: "2026-03-01", Type: finanzen.Buy, Quantity: 1, PriceCents: 100_00})
	if err != nil {
		t.Fatal(err)
	}
	tx.SecurityID, tx.Quantity = a.ID, 2
	if tx, err = fin.SaveTransaction(ctx, anna, tx); err != nil || tx.SecurityID != b.ID {
		t.Errorf("transaction moved: %+v %v", tx, err)
	}
	d, err := fin.SaveDividend(ctx, anna, finanzen.Dividend{SecurityID: b.ID, Date: "2026-03-02", Currency: "EUR", AmountCents: 1_00})
	if err != nil {
		t.Fatal(err)
	}
	d.SecurityID = a.ID
	if d, err = fin.SaveDividend(ctx, anna, d); err != nil || d.SecurityID != b.ID {
		t.Errorf("dividend moved: %+v %v", d, err)
	}
	if gone, err := fin.DeleteDividend(ctx, anna, d.ID); err != nil || gone.SecurityID != b.ID {
		t.Errorf("delete dividend: %+v %v", gone, err)
	}
	if y, err := fin.DraftYear(ctx, anna, 2025); err != nil || y.Currency != "EUR" || y.Year != 2025 {
		t.Errorf("draft year: %+v %v", y, err)
	}
	if _, err := fin.SaveYear(ctx, anna, finanzen.Year{Year: 2024, Currency: "CHF"}); err != nil {
		t.Fatal(err)
	}
	if y, _ := fin.DraftYear(ctx, anna, 2025); y.Currency != "CHF" {
		t.Errorf("draft year currency: %s", y.Currency)
	}
}

// editsStayVelo: a repair stays on its bike.
func editsStayVelo(t *testing.T, s *store.Store, anna account.Account, now time.Time) {
	t.Helper()
	ctx := context.Background()
	vs := &velo.Service{Repo: s.Velo(), Now: func() time.Time { return now }, Loc: time.UTC}
	bike := func(name string) velo.Bike {
		x, err := vs.SaveBike(ctx, anna, velo.Bike{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	b1, b2 := bike("Gravel"), bike("Stadt")
	rep, err := vs.SaveRepair(ctx, anna, velo.Repair{BikeID: b1.ID, Date: "2026-03-01", Title: "Kette"})
	if err != nil {
		t.Fatal(err)
	}
	rep.BikeID, rep.Title = b2.ID, "Kette und Ritzel"
	if rep, err = vs.SaveRepair(ctx, anna, rep); err != nil || rep.BikeID != b1.ID {
		t.Errorf("repair moved: %+v %v", rep, err)
	}
}

// recurringKeepsItsDay: an unchanged next date keeps day 31; a new one sets the day.
func recurringKeepsItsDay(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	_, ag, acc := ausgabenSetup(t)
	g, err := ag.CreateGroup(ctx, acc["anna"], "Fix", []string{"ben"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := ag.SaveRecurring(ctx, acc["anna"], ausgaben.Recurring{GroupID: g.ID, Description: "Miete", Category: "rent", Amount: 100_00, Currency: "EUR",
		PaidBy: "anna", Shares: ausgaben.Equal(g, 100_00, "anna", g.Members), Day: 31, Next: "2026-04-30"})
	if err != nil {
		t.Fatal(err)
	}
	r.Day, r.Amount, r.Shares = 30, 110_00, ausgaben.Equal(g, 110_00, "anna", g.Members) // the form derives the day from the date
	if r, err = ag.SaveRecurring(ctx, acc["anna"], r); err != nil || r.Day != 31 {
		t.Errorf("unchanged next date lost day 31: %+v %v", r, err)
	}
	r.Next, r.Day = "2026-05-15", 15
	if r, err = ag.SaveRecurring(ctx, acc["anna"], r); err != nil || r.Day != 15 {
		t.Errorf("new next date: %+v %v", r, err)
	}
}

// TestAdminOnlyAndPeople: what only an admin sees, and who can be added to a group.
func TestAdminOnlyAndPeople(t *testing.T) {
	t.Parallel()
	s, ag, acc := ausgabenSetup(t)
	ctx := context.Background()
	as := &account.Service{Repo: s.Accounts()}
	if _, err := as.List(ctx, acc["ben"]); !errors.Is(err, account.ErrForbidden) {
		t.Errorf("ben lists accounts: %v", err)
	}
	if _, err := as.Get(ctx, acc["ben"], "anna"); !errors.Is(err, account.ErrForbidden) {
		t.Errorf("ben loads an account: %v", err)
	}
	if all, err := as.List(ctx, acc["anna"]); err != nil || len(all) != 4 {
		t.Errorf("admin list: %d %v", len(all), err)
	}
	fin := &finanzen.Service{Repo: s.Finanzen(), Market: s.Finanzen(), Base: "EUR"}
	if _, err := fin.LastRun(ctx, acc["ben"]); !errors.Is(err, finanzen.ErrAdminOnly) {
		t.Errorf("ben sees the refresh status: %v", err)
	}
	off := acc["kim"]
	off.Status = account.Disabled
	if err := s.Accounts().Update(ctx, off); err != nil {
		t.Fatal(err)
	}
	if _, err := as.Active(ctx, "kim"); !errors.Is(err, account.ErrNotFound) {
		t.Errorf("disabled account active: %v", err)
	}
	if a, err := as.Active(ctx, "ben"); err != nil || a.ID != "ben" {
		t.Errorf("active: %+v %v", a, err)
	}

	checkCandidates(t, ag, acc)
}

func idsOf(as []account.Account) (out []string) {
	for _, a := range as {
		out = append(out, a.ID)
	}
	return out
}

// checkCandidates: candidates are active, with access, not yet a member, not oneself.
func checkCandidates(t *testing.T, ag *ausgaben.Service, acc map[string]account.Account) {
	t.Helper()
	ctx := context.Background()
	g, err := ag.CreateGroup(ctx, acc["anna"], "Haushalt", []string{"ben"})
	if err != nil {
		t.Fatal(err)
	}
	ids := idsOf
	if cs, err := ag.Candidates(ctx, acc["anna"], ausgaben.Group{}); err != nil || len(cs) != 1 || cs[0].ID != "ben" {
		t.Errorf("new group candidates: %v %v", ids(cs), err) // kim disabled, zoe without access
	}
	if cs, _ := ag.Candidates(ctx, acc["anna"], g); len(cs) != 0 {
		t.Errorf("group candidates: %v", ids(cs))
	}
	if ms, err := ag.Members(ctx, acc["ben"], g); err != nil || len(ms) != 2 || ms[0].ID != "anna" {
		t.Errorf("members: %v %v", ids(ms), err)
	}
	if _, err := ag.Members(ctx, acc["zoe"], g); !errors.Is(err, ausgaben.ErrNotFound) {
		t.Errorf("zoe sees members: %v", err)
	}
}
