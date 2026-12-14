// Package demo builds the public demo: a fictional family's data, entered
// through the domain services (so it passes the same validation as user
// input), and a static export of the rendered pages for GitHub Pages.
package demo

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
	"github.com/tiliavir/allmend/internal/commute"
	"github.com/tiliavir/allmend/internal/finanzen"
	"github.com/tiliavir/allmend/internal/links"
	"github.com/tiliavir/allmend/internal/pages"
	"github.com/tiliavir/allmend/internal/places"
	"github.com/tiliavir/allmend/internal/schiffe"
	"github.com/tiliavir/allmend/internal/velo"
)

// AdminEmail is the demo's first admin; the export shows the app as this account.
const AdminEmail = "anna@example.org"

// Deps are the services the seed writes through.
type Deps struct {
	Accounts *account.Service
	Links    *links.Service
	Pages    *pages.Service
	Commute  *commute.Service
	Velo     *velo.Service
	Finanzen *finanzen.Service
	Schiffe  *schiffe.Service
	Ausgaben *ausgaben.Service
	Places   *places.Service
}

type seeder struct {
	Deps
	rnd   *rand.Rand
	today time.Time // local date, midnight
	loc   *time.Location
}

// Seed fills an empty database with the demo family. The admin must exist
// (Accounts.EnsureAdmin with AdminEmail). Dates are relative to now, so the
// current year always has data; the same seed gives the same data.
func Seed(ctx context.Context, d Deps, now time.Time, loc *time.Location) (account.Account, error) {
	y, m, day := now.In(loc).Date()
	s := &seeder{Deps: d, rnd: rand.New(rand.NewPCG(1866, 2026)), today: time.Date(y, m, day, 0, 0, 0, 0, time.UTC), loc: loc} //nolint:gosec // demo data, not security
	anna, err := d.Accounts.Repo.ByEmail(ctx, AdminEmail)
	if err != nil {
		return anna, fmt.Errorf("demo: admin: %w", err)
	}
	steps := []struct {
		name string
		run  func(context.Context, *family) error
	}{
		{"accounts", s.accounts},
		{"links", s.links},
		{"pages", s.pages},
		{"velo", s.velo},
		{"commute", s.commute},
		{"finanzen", s.finanzen},
		{"places", s.places},
		{"schiffe", s.schiffe},
		{"ausgaben", s.ausgaben},
	}
	f := &family{anna: anna}
	for _, st := range steps {
		if err := st.run(ctx, f); err != nil {
			return anna, fmt.Errorf("demo: seed %s: %w", st.name, err)
		}
	}
	return f.anna, nil
}

type family struct{ anna, ben, mia account.Account }

func (s *seeder) date(daysAgo int) string {
	return s.today.AddDate(0, 0, -daysAgo).Format(time.DateOnly)
}

// ── accounts, links ───────────────────────────────────

func (s *seeder) accounts(ctx context.Context, f *family) error {
	all := []account.Module{account.Velo, account.Arbeitswege, account.Orte, account.Seiten, account.Schiffe, account.Ausgaben}
	var err error
	if f.anna, err = s.Accounts.Update(ctx, f.anna, f.anna.ID, account.Changes{
		Email: AdminEmail, Name: "Anna", IsAdmin: true, Status: account.Active, Modules: f.anna.Modules,
	}); err != nil {
		return err
	}
	add := func(email, name string, mods []account.Module) (account.Account, error) {
		a, err := s.Accounts.Invite(ctx, f.anna, account.Changes{Email: email, Name: name, Modules: mods})
		if err != nil {
			return a, err
		}
		return s.Accounts.Update(ctx, f.anna, a.ID, account.Changes{Email: email, Name: name, Status: account.Active, Modules: mods})
	}
	if f.ben, err = add("ben@example.org", "Ben", all); err != nil {
		return err
	}
	if f.mia, err = add("mia@example.org", "Mia", []account.Module{account.Seiten, account.Schiffe}); err != nil {
		return err
	}
	_, err = s.Accounts.Invite(ctx, f.anna, account.Changes{Email: "oma@example.org", Name: "Oma", Modules: []account.Module{account.Seiten}})
	return err
}

func (s *seeder) links(ctx context.Context, _ *family) error {
	for _, l := range []links.Link{
		{Name: "Aufgaben", URL: "https://aufgaben.example.org", Icon: "check", Description: "Gemeinsame To-dos", Public: true},
		{Name: "Kalender", URL: "https://kalender.example.org", Icon: "cal", Description: "Familienkalender (CalDAV)", Public: true},
		{Name: "PDF-Werkzeuge", URL: "https://pdf.example.org", Icon: "pdf", Description: "Zusammenfügen, drehen, verkleinern"},
		{Name: "Rezepte", URL: "https://rezepte.example.org", Icon: "book", Description: "Unsere Lieblingsrezepte", Public: true},
		{Name: "NAS", URL: "https://nas.example.org", Icon: "server", Description: "Dateien und Backups"},
	} {
		if _, err := s.Links.Create(ctx, l); err != nil {
			return err
		}
	}
	return nil
}

// ── pages ─────────────────────────────────────────────

func (s *seeder) pages(ctx context.Context, f *family) error {
	shop, err := s.Pages.Create(ctx, f.anna, "", "Einkaufsliste", "# Wochenmarkt\n\n- [ ] Äpfel\n- [ ] Bergkäse\n- [x] Eier\n- [ ] Brot\n\n# Drogerie\n\n- [ ] Zahnpasta\n- [x] Sonnencreme\n", pages.Public)
	if err != nil {
		return err
	}
	if _, err := s.Pages.Save(ctx, f.ben, shop.Slug, shop.Version, shop.Title, shop.Body+"\n# Velo\n\n- [ ] Kettenöl\n"); err != nil {
		return err
	}
	home, err := s.Pages.Create(ctx, f.anna, "", "Haus und Technik", "Alles rund ums Haus. Die Unterseiten stehen unten.\n", pages.Public)
	if err != nil {
		return err
	}
	if _, err := s.Pages.Create(ctx, f.anna, home.ID, "Heimnetz", "Wie unser Netz aufgebaut ist.\n\n```mermaid\ngraph TD\n  I((Internet)) --> R[Router]\n  R --> W[WLAN]\n  R --> G[Gäste-WLAN]\n  R --> N[NAS]\n  N --> A[Allmend]\n  N --> K[Kalender]\n  W --> P[Laptops und Handys]\n  G --> T[Fernseher]\n```\n\n| Gerät | Netz |\n|---|---|\n| NAS | WLAN, fest |\n| Drucker | WLAN |\n| Fernseher | Gäste |\n", pages.Rights{ReadAll: true}); err != nil {
		return err
	}
	if _, err := s.Pages.Create(ctx, f.ben, home.ID, "Heizung", "Wartung jedes Jahr im September.\n\n- [ ] Termin vereinbaren\n- [ ] Filter kaufen\n", pages.Public); err != nil {
		return err
	}
	_, err = s.Pages.Create(ctx, f.anna, "", "Sommerferien", "Ideen für den Sommer:\n\n1. Velotour um den Bodensee\n2. Zelten am See\n3. **Ein** Regentag im Museum\n\n- [ ] Zelt prüfen\n- [ ] Fähre nachschauen\n",
		pages.Rights{Readers: []string{f.ben.ID, f.mia.ID}, Writers: []string{f.ben.ID}})
	return err
}

// ── velo ──────────────────────────────────────────────

var tourNames = []string{"Feierabendrunde", "Hügelrunde", "Seerunde", "Sonntagsausfahrt", "Gravel-Schlaufe", "Zum Bäcker", "Waldrunde", "Über den Pass"}

func (s *seeder) velo(ctx context.Context, f *family) error {
	gravel, err := s.Velo.SaveBike(ctx, f.anna, velo.Bike{Name: "Gravel", Brand: "Feldweg", Model: "GR 2", Acquired: s.date(900), PurchaseCents: 249000, AccessoriesCents: 18950, Color: "#5c7a3e"})
	if err != nil {
		return err
	}
	city, err := s.Velo.SaveBike(ctx, f.anna, velo.Bike{Name: "Stadtvelo", Brand: "Altstadt", Acquired: s.date(1600), PurchaseCents: 89000, Color: "#3e5c7a", Notes: "Mit Körbchen."})
	if err != nil {
		return err
	}
	if err := s.annaTours(ctx, f, gravel, city); err != nil {
		return err
	}
	if err := s.veloExtras(ctx, f, gravel, city); err != nil {
		return err
	}
	return s.benTours(ctx, f)
}

// annaTours: tours on about 3 years of days, more in summer, mostly on the gravel bike.
func (s *seeder) annaTours(ctx context.Context, f *family, gravel, city velo.Bike) error {
	start := time.Date(s.today.Year()-2, 1, 1, 0, 0, 0, 0, time.UTC)
	for d := start; !d.After(s.today); d = d.AddDate(0, 0, 1) {
		season := 0.5 - 0.5*math.Cos(2*math.Pi*float64(d.YearDay())/365)
		if s.rnd.Float64() > 0.06+0.3*season {
			continue
		}
		if _, err := s.Velo.SaveTour(ctx, f.anna, s.randomTour(d, season, gravel, city)); err != nil {
			return err
		}
	}
	return nil
}

// randomTour on day d: a quarter are short city rides, the rest gravel tours.
func (s *seeder) randomTour(d time.Time, season float64, gravel, city velo.Bike) velo.Tour {
	t := velo.Tour{Date: d.Format(time.DateOnly), BikeID: gravel.ID}
	if s.rnd.IntN(4) == 0 {
		t.BikeID, t.DistanceKm, t.ElevationM = city.ID, round1(4+s.rnd.Float64()*12), s.rnd.IntN(80)
		t.Title = "Zum Bäcker"
	} else {
		t.DistanceKm = round1(20 + s.rnd.Float64()*60 + 30*season*s.rnd.Float64())
		t.ElevationM = int(t.DistanceKm * (6 + s.rnd.Float64()*12))
		t.Title = tourNames[s.rnd.IntN(len(tourNames))]
	}
	return t
}

// veloExtras: repairs, year comments and monthly goals.
func (s *seeder) veloExtras(ctx context.Context, f *family, gravel, city velo.Bike) error {
	odo := 4120.0
	for _, r := range []velo.Repair{
		{BikeID: gravel.ID, Date: s.date(640), CostCents: 4590, Title: "Kette und Kassette", OdometerKm: &odo},
		{BikeID: gravel.ID, Date: s.date(300), CostCents: 7900, Title: "Neue Reifen", Comment: "Etwas breiter, 45 mm."},
		{BikeID: gravel.ID, Date: s.date(40), CostCents: 12000, Title: "Service"},
		{BikeID: city.ID, Date: s.date(500), CostCents: 1890, Title: "Licht"},
	} {
		if _, err := s.Velo.SaveRepair(ctx, f.anna, r); err != nil {
			return err
		}
	}
	y := s.today.Year()
	for year, c := range map[int]string{y - 2: "Das erste Jahr mit dem **Gravel**.", y - 1: "Viel Regen im Frühling, dafür ein langer Herbst."} {
		if err := s.Velo.SetComment(ctx, f.anna, year, c); err != nil {
			return err
		}
	}
	for i := range 3 {
		m := s.today.AddDate(0, -i, 0)
		if err := s.Velo.SetGoal(ctx, f.anna, m.Year(), int(m.Month()), float64(200+50*i)); err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) benTours(ctx context.Context, f *family) error {
	mtb, err := s.Velo.SaveBike(ctx, f.ben, velo.Bike{Name: "Bergvelo", Color: "#7a3e5c"})
	if err != nil {
		return err
	}
	for i := 3; i < 400; i += 9 + s.rnd.IntN(9) {
		if _, err := s.Velo.SaveTour(ctx, f.ben, velo.Tour{Date: s.date(i), BikeID: mtb.ID, DistanceKm: round1(15 + s.rnd.Float64()*30), ElevationM: 300 + s.rnd.IntN(700), Title: "Trail"}); err != nil {
			return err
		}
	}
	return nil
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// ── commute ───────────────────────────────────────────

var workdays = [12]float64{21, 20, 22, 20, 20, 21, 23, 21, 22, 21, 20, 19}

// commuteMonth is month i: holidays in August, bike rides April to
// September if the person rides, a share ho of home office.
func (s *seeder) commuteMonth(i int, ho float64, rides bool) commute.Month {
	m := commute.Month{Workdays: workdays[i]}
	if i == 7 {
		m.Holidays = 10
	}
	m.Krank = float64(s.rnd.IntN(2))
	left := m.Workdays - m.Holidays - m.Krank
	m.HomeOffice = math.Round(left * ho)
	if rides && i >= 3 && i <= 8 {
		m.Bike = float64(2 + s.rnd.IntN(4))
	}
	m.CarTrain = left - m.HomeOffice - m.Bike
	return m
}

func (s *seeder) commute(ctx context.Context, f *family) error {
	for _, p := range []struct {
		a              account.Account
		car, train, bk float64
		ho             float64 // share of home office
	}{{f.anna, 6, 32, 9, 0.4}, {f.ben, 18, 0, 0, 0.2}} {
		for year := s.today.Year() - 1; year <= s.today.Year(); year++ {
			y := commute.Year{Year: year, CarDistKm: p.car, TrainDistKm: p.train, BikeDistKm: p.bk}
			last := 12
			if year == s.today.Year() {
				last = int(s.today.Month()) - 1 // only completed months
			}
			for i := range last {
				y.Months[i] = s.commuteMonth(i, p.ho, p.bk > 0)
			}
			if _, err := s.Commute.Create(ctx, p.a, y); err != nil {
				return err
			}
		}
	}
	return nil
}

// ── places ────────────────────────────────────────────

// A three-day ride around Lake Constance, one GPS point every few minutes.
var lakeRoute = [][3]float64{ // lat, lon, day
	{47.6603, 9.1758, 0}, {47.6950, 9.2700, 0}, {47.7590, 9.3750, 0}, {47.6560, 9.4790, 0},
	{47.6560, 9.4790, 1}, {47.5970, 9.5900, 1}, {47.5440, 9.6850, 1}, {47.5050, 9.7420, 1},
	{47.5050, 9.7420, 2}, {47.4900, 9.5600, 2}, {47.5600, 9.3800, 2}, {47.6580, 9.1750, 2},
}

// Workdays around Basel: home, office, back.
var basel = [][2]float64{{47.5480, 7.5880}, {47.5560, 7.5930}, {47.5600, 7.6000}, {47.5640, 7.6080}}

// places seeds a trip from a KML file and the location history from a
// Timeline.json, both through the importers.
func (s *seeder) places(ctx context.Context, f *family) error {
	first := s.today.AddDate(0, 0, -60)
	if err := s.trips(ctx, f, first); err != nil {
		return err
	}
	tl := &timelineDoc{loc: s.loc}
	for d := range 3 {
		day := first.AddDate(0, 0, d)
		tl.path(s.lakeDay(d), tl.local(day, 9, 0), 3*time.Minute)
		end := lakeRoute[4*d+3]
		tl.stay("UNKNOWN", end[0], end[1], tl.local(day, 18, 0), tl.local(day.AddDate(0, 0, 1), 8, 30))
	}
	for d := 14; d >= 1; d-- {
		day := s.today.AddDate(0, 0, -d)
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		tl.stay("HOME", basel[0][0], basel[0][1], tl.local(day, 0, 0), tl.local(day, 7, 30))
		tl.path(basel, tl.local(day, 7, 35), 5*time.Minute)
		tl.stay("WORK", basel[3][0], basel[3][1], tl.local(day, 7, 55), tl.local(day, 17, 0))
		back := slices.Clone(basel)
		slices.Reverse(back)
		tl.path(back, tl.local(day, 17, 10), 6*time.Minute)
	}
	_, err := s.Places.ImportTimeline(ctx, f.anna, "Timeline.json", strings.NewReader(tl.json()))
	return err
}

// trips imports Anna's lake tour (starting first) and Ben's Tuscany trip.
func (s *seeder) trips(ctx context.Context, f *family, first time.Time) error {
	var kml strings.Builder
	kml.WriteString(`<?xml version="1.0" encoding="UTF-8"?><kml xmlns="http://www.opengis.net/kml/2.2"><Document><name>Bodensee-Runde</name>` +
		`<description>Drei Tage mit dem Velo einmal um den See.</description>`)
	for _, p := range []struct {
		name     string
		lat, lon float64
	}{{"Konstanz", 47.6603, 9.1758}, {"Meersburg", 47.6950, 9.2700}, {"Friedrichshafen", 47.6560, 9.4790}, {"Bregenz", 47.5050, 9.7420}, {"Arbon", 47.5160, 9.4330}} {
		fmt.Fprintf(&kml, `<Placemark><name>%s</name><Point><coordinates>%.4f,%.4f</coordinates></Point></Placemark>`, p.name, p.lon, p.lat)
	}
	kml.WriteString(`<Placemark><name>Route</name><LineString><coordinates>`)
	for _, p := range lakeRoute {
		fmt.Fprintf(&kml, "%.4f,%.4f ", p[1], p[0])
	}
	kml.WriteString(`</coordinates></LineString></Placemark></Document></kml>`)
	trip := places.TripForm{DateFrom: first.Format(time.DateOnly), DateTo: first.AddDate(0, 0, 2).Format(time.DateOnly)}
	if _, err := s.Places.ImportTrip(ctx, f.anna, "bodensee.kml", []byte(kml.String()), trip); err != nil {
		return err
	}
	ben := `<kml><Document><name>Toskana</name><Placemark><name>Siena</name><Point><coordinates>11.3308,43.3188</coordinates></Point></Placemark>` +
		`<Placemark><name>Florenz</name><Point><coordinates>11.2558,43.7696</coordinates></Point></Placemark></Document></kml>`
	_, err := s.Places.ImportTrip(ctx, f.ben, "toskana.kml", []byte(ben), places.TripForm{DateFrom: s.date(120), DateTo: s.date(110)})
	return err
}

// lakeDay are the GPS points of day d of the lake tour: 20 per leg, a bit noisy.
func (s *seeder) lakeDay(d int) [][2]float64 {
	var pts [][2]float64
	for i := 0; i+1 < len(lakeRoute); i++ {
		a, b := lakeRoute[i], lakeRoute[i+1]
		if int(a[2]) != d || a[2] != b[2] {
			continue
		}
		for k := range 20 {
			t := float64(k) / 20
			pts = append(pts, [2]float64{a[0] + (b[0]-a[0])*t + (s.rnd.Float64()-0.5)*0.002, a[1] + (b[1]-a[1])*t + (s.rnd.Float64()-0.5)*0.002})
		}
	}
	return pts
}

// timelineDoc builds a Timeline.json in the phone's format.
type timelineDoc struct {
	loc  *time.Location
	segs []string
}

func (tl *timelineDoc) at(t time.Time) string {
	return t.In(tl.loc).Format("2006-01-02T15:04:05.000-07:00")
}

func latLng(lat, lon float64) string { return fmt.Sprintf("%.6f°, %.6f°", lat, lon) }

func (tl *timelineDoc) local(day time.Time, h, m int) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, tl.loc)
}

// path adds a timelinePath of pts, one every step from start.
func (tl *timelineDoc) path(pts [][2]float64, start time.Time, step time.Duration) {
	var b strings.Builder
	for k, p := range pts {
		if k > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"point":%q,"time":%q}`, latLng(p[0], p[1]), tl.at(start.Add(time.Duration(k)*step)))
	}
	end := start.Add(time.Duration(len(pts)-1) * step)
	tl.segs = append(tl.segs, fmt.Sprintf(`{"startTime":%q,"endTime":%q,"timelinePath":[%s]}`, tl.at(start), tl.at(end), b.String()))
}

// stay adds a visit of the given semantic type.
func (tl *timelineDoc) stay(kind string, lat, lon float64, from, to time.Time) {
	tl.segs = append(tl.segs, fmt.Sprintf(`{"startTime":%q,"endTime":%q,"visit":{"hierarchyLevel":0,"probability":0.9,"topCandidate":{"placeId":"demo","semanticType":%q,"probability":0.8,"placeLocation":{"latLng":%q}}}}`,
		tl.at(from), tl.at(to), kind, latLng(lat, lon)))
}

func (tl *timelineDoc) json() string {
	return `{"semanticSegments":[` + strings.Join(tl.segs, ",") + `],"rawSignals":[],"userLocationProfile":{}}`
}

// ── schiffe ───────────────────────────────────────────

func (s *seeder) schiffe(ctx context.Context, f *family) error {
	// A finished classic game, a salvo game and a sea-mines game in the middle.
	if err := s.game(ctx, f.mia, f.anna, schiffe.Classic, -1); err != nil {
		return err
	}
	if err := s.game(ctx, f.anna, f.ben, schiffe.Salvo, 6); err != nil {
		return err
	}
	return s.game(ctx, f.ben, f.anna, schiffe.Mines, 14)
}

// game plays turns (−1: until the end) with random but legal shots.
// randomShots are as many random cells as p may fire at, none shot at,
// blocked or part of a sunk ship (also ships lost on a mine).
func (s *seeder) randomShots(g schiffe.Game, p string) [][2]int {
	n := g.Variant.Size()
	target := g.Opponent(p)
	blocked := g.Blocked(target)
	for _, sh := range g.ShotsAt(target) {
		blocked[[2]int{sh.X, sh.Y}] = true
	}
	for _, sh := range g.SunkShips(target) {
		for _, c := range sh.Cells() {
			blocked[c] = true
		}
	}
	want := min(g.ShotsPerTurn(p), n*n-len(blocked))
	var cells [][2]int
	for len(cells) < want {
		c := [2]int{s.rnd.IntN(n), s.rnd.IntN(n)}
		if !blocked[c] {
			blocked[c] = true
			cells = append(cells, c)
		}
	}
	return cells
}

// firstAfloat is the index of p's first ship afloat (fleets go largest first).
func firstAfloat(g schiffe.Game, p string) int {
	for i := range g.FleetOf(p) {
		if g.Afloat(p, i) {
			return i
		}
	}
	return schiffe.NoShip
}

func (s *seeder) game(ctx context.Context, a, b account.Account, v schiffe.Variant, turns int) error {
	g, err := s.Schiffe.Challenge(ctx, a, b.ID, v, false, true)
	if err != nil {
		return err
	}
	n := v.Size()
	for _, p := range []account.Account{a, b} {
		ships, mines := schiffe.RandomSetup(s.rnd, n, v.Mines(), false)
		if g, err = s.Schiffe.Place(ctx, p, g.ID, ships, mines); err != nil {
			return err
		}
	}
	players := map[string]account.Account{a.ID: a, b.ID: b}
	for turn := 0; g.Status == schiffe.Playing && turn != turns; turn++ {
		p := players[g.Turn]
		cells := s.randomShots(g, p.ID)
		ship := schiffe.NoShip
		if v.Mines() > 0 {
			ship = firstAfloat(g, p.ID) // the largest ship afloat fires
		}
		if g, _, err = s.Schiffe.Fire(ctx, p, g.ID, cells, ship); err != nil {
			return err
		}
	}
	return nil
}

// ── ausgaben ──────────────────────────────────────────

// recurring adds monthly rent and electricity, started a few months ago:
// opening the group books the due months.
func (s *seeder) recurring(ctx context.Context, f *family, g ausgaben.Group) error {
	first := s.today.AddDate(0, -4, 0)
	for _, r := range []struct {
		desc, cat string
		amount    int64
		payer     account.Account
		day       int
	}{
		{"Miete", "rent", 1_480_00, f.anna, 1},
		{"Strom", "electricity", 86_00, f.ben, 28},
	} {
		next := ausgaben.Clamp(first.Format("2006-01"), r.day)
		if _, err := s.Ausgaben.SaveRecurring(ctx, r.payer, ausgaben.Recurring{GroupID: g.ID, Description: r.desc, Category: r.cat,
			Amount: r.amount, Currency: "EUR", PaidBy: r.payer.ID, Shares: ausgaben.Equal(g, r.amount, r.payer.ID, g.Members), Day: r.day, Next: next}); err != nil {
			return err
		}
	}
	return nil
}

// shopping adds two dozen random shared expenses.
func (s *seeder) shopping(ctx context.Context, f *family, g ausgaben.Group) error {
	shops := []struct{ desc, cat string }{{"Wochenmarkt", "groceries"}, {"Grossverteiler", "groceries"}, {"Drogerie", "household_supplies"}, {"Baumarkt", "maintenance"}, {"Tierarzt", "pets"}, {"Pizzeria", "dining_out"}, {"Kino", "movies"}, {"Tankstelle", "gas_fuel"}}
	for i := range 24 {
		sh := shops[s.rnd.IntN(len(shops))]
		payer := f.anna
		if s.rnd.IntN(2) == 0 {
			payer = f.ben
		}
		amount := int64(800 + s.rnd.IntN(12000))
		if _, err := s.Ausgaben.SaveEntry(ctx, payer, ausgaben.Entry{GroupID: g.ID, Kind: ausgaben.Expense, Date: s.date(4 + i*5), Description: sh.desc,
			Category: sh.cat, Amount: amount, Currency: "EUR", PaidBy: payer.ID, Shares: ausgaben.Equal(g, amount, payer.ID, g.Members)}); err != nil {
			return err
		}
	}
	return nil
}

// settle evens out the EUR balance six weeks ago, so the group page shows
// the entries since then and older ones are in the archive; cut is the
// payments' day.
func (s *seeder) settle(ctx context.Context, f *family, g ausgaben.Group) (string, error) {
	_, entries, err := s.Ausgaben.Load(ctx, f.anna, g.ID)
	if err != nil {
		return "", err
	}
	cut := s.freeDay(entries, 42)
	var before []ausgaben.Entry
	for _, e := range entries {
		if e.Currency == "EUR" && e.Date < cut {
			before = append(before, e)
		}
	}
	for _, b := range ausgaben.Balances(g, before) {
		if err := s.pay(ctx, f, g, cut, ausgaben.Settle(b)); err != nil {
			return "", err
		}
	}
	return cut, nil
}

// freeDay is the first day from ago days back on without an entry: the
// payment's day must have no other entry, or the order within the day
// would decide whether it settles.
func (s *seeder) freeDay(entries []ausgaben.Entry, ago int) string {
	used := map[string]bool{}
	for _, e := range entries {
		used[e.Date] = true
	}
	for used[s.date(ago)] {
		ago++
	}
	return s.date(ago)
}

// pay books the transfers as payments on day.
func (s *seeder) pay(ctx context.Context, f *family, g ausgaben.Group, day string, ts []ausgaben.Transfer) error {
	for _, t := range ts {
		payer := f.anna
		if t.From == f.ben.ID {
			payer = f.ben
		}
		if _, err := s.Ausgaben.SaveEntry(ctx, payer, ausgaben.Entry{GroupID: g.ID, Kind: ausgaben.Payment, Date: day, Description: "Ausgleich",
			Amount: t.Amount, Currency: t.Currency, PaidBy: t.From, Shares: []ausgaben.Share{{AccountID: t.To, Amount: t.Amount}}}); err != nil {
			return err
		}
	}
	return nil
}

func (s *seeder) ausgaben(ctx context.Context, f *family) error {
	// Two days ago: the group and its history. Anna looked at it the day
	// after; then Ben changed things, which her next visit marks.
	now := s.Ausgaben.Now
	defer func() { s.Ausgaben.Now = now }()
	at := func(ago time.Duration) { s.Ausgaben.Now = func() time.Time { return now().Add(-ago) } }
	at(48 * time.Hour)
	g, err := s.Ausgaben.CreateGroup(ctx, f.anna, "Haushalt", []string{f.ben.ID})
	if err != nil {
		return err
	}
	if err := s.recurring(ctx, f, g); err != nil {
		return err
	}
	if err := s.shopping(ctx, f, g); err != nil {
		return err
	}
	// A ski weekend in Switzerland, paid by Ben, Anna's share is bigger.
	if _, err := s.Ausgaben.SaveEntry(ctx, f.ben, ausgaben.Entry{GroupID: g.ID, Kind: ausgaben.Expense, Date: s.date(40), Description: "Skipass",
		Category: "sports", Amount: 196_00, Currency: "CHF", PaidBy: f.ben.ID, Shares: []ausgaben.Share{{AccountID: f.anna.ID, Amount: 112_00}, {AccountID: f.ben.ID, Amount: 84_00}}}); err != nil {
		return err
	}
	cut, err := s.settle(ctx, f, g)
	if err != nil {
		return err
	}
	at(36 * time.Hour)
	if _, err := s.Ausgaben.Visit(ctx, f.anna, g.ID, true); err != nil {
		return err
	}
	at(3 * time.Hour)
	return s.benChanges(ctx, f, g, cut)
}

// benChanges: since Anna's last visit Ben added, changed and deleted entries,
// raised the electricity and corrected the ski pass (CHF).
func (s *seeder) benChanges(ctx context.Context, f *family, g ausgaben.Group, cut string) error {
	_, entries, err := s.Ausgaben.Load(ctx, f.ben, g.ID)
	if err != nil {
		return err
	}
	v, err := s.Ausgaben.Open(ctx, f.ben, g.ID, ausgaben.GroupQuery{})
	if err != nil {
		return err
	}
	open, ski := annasOpen(entries, f.anna.ID, cut)
	if len(open) < 2 || ski.ID == "" {
		return fmt.Errorf("demo: too few entries to change (%d)", len(open))
	}
	if _, err := s.Ausgaben.SaveEntry(ctx, f.ben, ausgaben.Entry{GroupID: g.ID, Kind: ausgaben.Expense, Date: s.date(1), Description: "Coop",
		Category: "groceries", Amount: 84_30, Currency: "EUR", PaidBy: f.ben.ID, Shares: ausgaben.Equal(g, 84_30, f.ben.ID, g.Members)}); err != nil {
		return err
	}
	e := open[0]
	e.Amount += 9_00
	e.Shares = ausgaben.Equal(g, e.Amount, e.PaidBy, g.Members)
	if _, err := s.Ausgaben.SaveEntry(ctx, f.ben, e); err != nil {
		return err
	}
	if err := s.Ausgaben.DeleteEntry(ctx, f.ben, g.ID, open[1].ID, open[1].Version); err != nil {
		return err
	}
	ski.Amount, ski.Shares = 204_00, []ausgaben.Share{{AccountID: f.anna.ID, Amount: 116_00}, {AccountID: f.ben.ID, Amount: 88_00}}
	if _, err := s.Ausgaben.SaveEntry(ctx, f.ben, ski); err != nil {
		return err
	}
	for _, row := range v.Recurrings {
		if r := row.Recurring; r.Description == "Strom" {
			r.Amount, r.Shares = 89_00, ausgaben.Equal(g, 89_00, r.PaidBy, g.Members)
			_, err = s.Ausgaben.SaveRecurring(ctx, f.ben, r)
		}
	}
	return err
}

// annasOpen are Anna's open EUR expenses after cut (newest first) and the
// ski pass.
func annasOpen(entries []ausgaben.Entry, anna, cut string) (open []ausgaben.Entry, ski ausgaben.Entry) {
	for _, e := range entries {
		switch {
		case e.Description == "Skipass":
			ski = e
		case e.Currency == "EUR" && e.Kind == ausgaben.Expense && e.Date > cut && e.RecurringID == "" && e.PaidBy == anna:
			open = append(open, e)
		}
	}
	return open, ski
}
