package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/commute"
	"github.com/tiliavir/allmend/internal/places"
	"github.com/tiliavir/allmend/internal/store"
)

// TestDataScopeReadable: in the "privat, lesbar" modules Arbeitswege and
// Orte, others with access read an owner's data through the services;
// nobody else does.
func TestDataScopeReadable(t *testing.T) {
	t.Parallel()
	s, _ := open(t)
	acc := scopeAccounts(t, s)
	cs := &commute.Service{Repo: s.Commute(), Accounts: s.Accounts()}
	ps := &places.Service{Repo: s.Places(), Accounts: s.Accounts(), Loc: time.UTC}
	trip := scopeData(t, cs, ps, acc)
	benReads(t, cs, ps, acc["ben"], trip)
	// Nobody reads without access, from a disabled or an unknown owner.
	for _, c := range []struct{ viewer, owner string }{{"kim", "anna"}, {"anna", "off"}, {"anna", "nobody"}, {"kim", "kim"}} {
		cannotRead(t, cs, ps, acc[c.viewer], c.owner, trip.ID)
	}
	// The person picker lists the same accounts.
	as := account.Service{Repo: s.Accounts()}
	rs, err := as.Readable(context.Background(), acc["anna"], account.Orte)
	ids := idsOf(rs)
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"anna", "ben"}) {
		t.Errorf("readable for anna: %v %v", ids, err)
	}
	if rs, _ := as.Readable(context.Background(), acc["kim"], account.Orte); len(rs) != 0 {
		t.Errorf("readable for kim: %v", rs)
	}
}

// scopeAccounts: Anna (admin) and Ben with Arbeitswege and Orte, Kim with
// Velo only, and a disabled account.
func scopeAccounts(t *testing.T, s *store.Store) map[string]account.Account {
	t.Helper()
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	both := []account.Module{account.Arbeitswege, account.Orte}
	acc := map[string]account.Account{}
	for _, a := range []account.Account{ // the admin first: none may be the last admin disabled
		{ID: "anna", Status: account.Active, IsAdmin: true, Modules: both},
		{ID: "ben", Status: account.Active, Modules: both},
		{ID: "kim", Status: account.Active, Modules: []account.Module{account.Velo}},
		{ID: "off", Status: account.Disabled, Modules: both},
	} {
		id := a.ID
		a.Email, a.Theme, a.CreatedAt, a.UpdatedAt = id+"@example.org", account.ThemeAuto, now, now
		if err := s.Accounts().Insert(context.Background(), a); err != nil {
			t.Fatal(err)
		}
		acc[id] = a
	}
	return acc
}

// scopeData gives Anna and the disabled account a year and a trip; it
// returns Anna's trip.
func scopeData(t *testing.T, cs *commute.Service, ps *places.Service, acc map[string]account.Account) places.List {
	t.Helper()
	ctx := context.Background()
	kml := `<kml><Document><name>See</name><TimeSpan><begin>2025-09-20</begin><end>2025-09-22</end></TimeSpan>
<Placemark><name>Konstanz</name><Point><coordinates>9.17,47.66</coordinates></Point></Placemark>
<Placemark><name>Weg</name><LineString><coordinates>9.17,47.66 9.27,47.69</coordinates></LineString></Placemark></Document></kml>`
	trips := map[string]places.List{}
	for _, id := range []string{"anna", "off"} {
		if _, err := cs.Create(ctx, acc[id], commute.Year{Year: 2026}); err != nil {
			t.Fatal(err)
		}
		l, err := ps.ImportTrip(ctx, acc[id], id+".kml", []byte(kml), places.TripForm{})
		if err != nil {
			t.Fatal(err)
		}
		trips[id] = l
	}
	return trips["anna"]
}

// benReads Anna's years and trips.
func benReads(t *testing.T, cs *commute.Service, ps *places.Service, ben account.Account, trip places.List) {
	t.Helper()
	ctx := context.Background()
	if ys, err := cs.Years(ctx, ben, "anna"); err != nil || !slices.Equal(ys, []int{2026}) {
		t.Errorf("ben years: %v %v", ys, err)
	}
	if y, err := cs.Year(ctx, ben, "anna", 2026); err != nil || y.OwnerID != "anna" {
		t.Errorf("ben year: %+v %v", y, err)
	}
	if ls, err := ps.Trips(ctx, ben, "anna"); err != nil || len(ls) != 1 {
		t.Errorf("ben trips: %v %v", ls, err)
	}
	if l, places, track, err := ps.Trip(ctx, ben, "anna", trip.ID); err != nil || l.ID != trip.ID || len(places) != 1 || len(track) != 2 {
		t.Errorf("ben trip: %+v %d places %d track %v", l, len(places), len(track), err)
	}
}

// cannotRead: v reads nothing of owner.
func cannotRead(t *testing.T, cs *commute.Service, ps *places.Service, v account.Account, owner, tripID string) {
	t.Helper()
	ctx := context.Background()
	if _, err := cs.Years(ctx, v, owner); !errors.Is(err, commute.ErrNotFound) {
		t.Errorf("%s reads years of %s: %v", v.ID, owner, err)
	}
	if _, err := cs.Year(ctx, v, owner, 2026); !errors.Is(err, commute.ErrNotFound) {
		t.Errorf("%s reads year of %s: %v", v.ID, owner, err)
	}
	if _, err := ps.Trips(ctx, v, owner); !errors.Is(err, places.ErrNotFound) {
		t.Errorf("%s reads trips of %s: %v", v.ID, owner, err)
	}
	if _, _, _, err := ps.Trip(ctx, v, owner, tripID); !errors.Is(err, places.ErrNotFound) {
		t.Errorf("%s reads trip of %s: %v", v.ID, owner, err)
	}
}
