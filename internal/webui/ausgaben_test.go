package webui_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tiliavir/allmend/internal/ausgaben"
)

// agLogin invites email with the given modules and logs in with a password.
func (e *env) agLogin(admin *http.Client, email string, modules ...string) (*http.Client, string) {
	e.t.Helper()
	ctx := context.Background()
	e.post(admin, "/verwaltung/konten", url.Values{"email": {email}, "name": {strings.Split(email, "@")[0]}, "module": modules})
	adminAcc, _ := e.st.Accounts().ByEmail(ctx, adminEmail)
	acc, err := e.st.Accounts().ByEmail(ctx, email)
	if err != nil {
		e.t.Fatal(err)
	}
	pw, err := e.accounts.ResetPassword(ctx, adminAcc, acc.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	c := e.client()
	e.post(c, "/anmelden", url.Values{"email": {email}, "password": {pw}})
	e.post(c, "/konto/passwort", url.Values{"next": {"ein-langes-passwort"}})
	return c, acc.ID
}

func (e *env) upload(c *http.Client, path string, fields map[string]string, file string) *http.Response {
	e.t.Helper()
	return e.uploadAs(c, path, fields, "export.csv", file)
}

func (e *env) uploadAs(c *http.Client, path string, fields map[string]string, name, file string) *http.Response {
	e.t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("datei", name)
	_, _ = fw.Write([]byte(file))
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, e.srv.URL+path, &b)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

func flashOf(r *http.Response) string {
	for _, c := range r.Cookies() {
		if c.Name == "allmend_flash" {
			v, _ := url.QueryUnescape(c.Value)
			return v
		}
	}
	return ""
}

// agSeed creates a group with entries, a payment and a recurring expense,
// then Kim adds, changes and deletes something (marks for the admin), and
// returns the pages to render.
func agSeed(t *testing.T, e *env, admin *http.Client) map[string]string {
	t.Helper()
	kim, kimID := e.agLogin(admin, "kim.ag@example.org", "ausgaben")
	r := e.post(admin, "/ausgaben", url.Values{"name": {"Haushalt"}, "person": {kimID}})
	if r.StatusCode != http.StatusSeeOther {
		t.Fatalf("create group: %d", r.StatusCode)
	}
	g := r.Header.Get("Location")
	aid := adminID(e)
	if r := e.post(admin, g+"/eintraege", url.Values{"art": {"ausgabe"}, "date": {"2026-01-10"}, "description": {"Wochenmarkt"}, "category": {"groceries"},
		"amount": {"18,39"}, "currency": {"EUR"}, "paid_by": {kimID}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("expense: %d", r.StatusCode)
	}
	if r := e.post(admin, g+"/eintraege", url.Values{"art": {"ausgabe"}, "date": {"2026-01-12"}, "description": {"Velo"}, "category": {"bicycle"}, "amount": {"96.04"}, "currency": {"CHF"},
		"paid_by": {aid}, "aufteilung": {"betraege"}, "anteil_" + aid: {"60"}, "anteil_" + kimID: {"36.04"}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("fixed shares: %d", r.StatusCode)
	}
	if r := e.post(admin, g+"/eintraege", url.Values{"art": {"zahlung"}, "date": {"2025-12-01"}, "amount": {"5"}, "currency": {"EUR"},
		"paid_by": {aid}, "to": {kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("payment: %d", r.StatusCode)
	}
	if r := e.post(admin, g+"/wiederkehrend", url.Values{"description": {"Strom"}, "category": {"electricity"}, "amount": {"90"}, "currency": {"EUR"},
		"paid_by": {aid}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}, "next": {time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly)}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("recurring: %d", r.StatusCode)
	}
	gid := strings.TrimPrefix(g, "/ausgaben/")
	es, err := e.st.Ausgaben().Entries(context.Background(), aid, gid)
	if err != nil || len(es) != 3 {
		t.Fatalf("entries: %d %v", len(es), err)
	}
	rs, _ := e.st.Ausgaben().Recurrings(context.Background(), aid, gid)
	// Kim: a new entry, the market changed, the kiosk deleted, the recurring expense changed.
	if r := e.post(kim, g+"/eintraege", url.Values{"art": {"ausgabe"}, "date": {"2026-01-14"}, "description": {"Bäckerei"}, "category": {"groceries"},
		"amount": {"7,20"}, "currency": {"EUR"}, "paid_by": {kimID}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("kim's expense: %d", r.StatusCode)
	}
	if r := e.post(admin, g+"/eintraege", url.Values{"art": {"ausgabe"}, "date": {"2026-01-13"}, "description": {"Kiosk"}, "category": {"groceries"},
		"amount": {"3"}, "currency": {"EUR"}, "paid_by": {aid}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("kiosk: %d", r.StatusCode)
	}
	now, _ := e.st.Ausgaben().Entries(context.Background(), aid, gid)
	market, kiosk := es[1], now[0]
	if r := e.post(kim, g+"/eintraege/"+market.ID, url.Values{"art": {"ausgabe"}, "version": {"1"}, "date": {"2026-01-10"}, "description": {"Wochenmarkt"}, "category": {"groceries"},
		"amount": {"21,39"}, "currency": {"EUR"}, "paid_by": {kimID}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("kim's change: %d", r.StatusCode)
	}
	if r := e.post(kim, g+"/eintraege/"+kiosk.ID+"/loeschen", url.Values{"version": {"1"}, "confirm": {"1"}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("kim's delete: %d", r.StatusCode)
	}
	if r := e.post(kim, g+"/wiederkehrend/"+rs[0].ID, url.Values{"version": {"1"}, "description": {"Strom"}, "category": {"electricity"}, "amount": {"95"}, "currency": {"EUR"},
		"paid_by": {aid}, "aufteilung": {"gleich"}, "fuer": {aid, kimID}, "next": {rs[0].Next}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("kim's recurring change: %d", r.StatusCode)
	}
	return map[string]string{
		"ausgaben":              "/ausgaben",
		"ausgaben-gruppe":       g,
		"ausgaben-gruppe-alle":  g + "?jahr=",
		"ausgaben-neu":          g + "/neu",
		"ausgaben-zahlung":      g + "/neu?art=zahlung&von=" + kimID + "&an=" + aid + "&betrag=9.20&waehrung=EUR",
		"ausgaben-eintrag":      g + "/eintraege/" + es[len(es)-2].ID,
		"ausgaben-wiederkehr":   g + "/wiederkehrend/" + rs[0].ID,
		"ausgaben-wiederk-neu":  g + "/wiederkehrend/neu",
		"ausgaben-zahlung-edit": g + "/eintraege/" + es[len(es)-1].ID,
		"ausgaben-bearbeiten":   g + "/bearbeiten",
		"ausgaben-archiv":       g + "/archiv",
		"ausgaben-geloescht":    g + "/archiv?zeigen=geloescht",
		"ausgaben-eintrag-weg":  g + "/eintraege/" + kiosk.ID,
		"ausgaben-geaendert":    g + "/eintraege/" + market.ID,
		"ausgaben-eur":          g + "?waehrung=EUR",
		"ausgaben-statistik":    g + "/statistik",
		"ausgaben-stat-ich":     g + "/statistik?sicht=ich&jahr=alle&waehrung=CHF&bereich=transportation",
	}
}

func TestAusgaben(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	c := &agCase{e: e, admin: e.loginAdmin()}
	admin := c.admin
	c.kim, c.kimID = e.agLogin(admin, "kim@example.org", "ausgaben")
	c.mia, c.miaID = e.agLogin(admin, "mia@example.org", "ausgaben")
	lou, _ := e.agLogin(admin, "lou@example.org", "seiten")
	c.aid = adminID(e)

	if r, _ := e.get(lou, "/ausgaben"); r.StatusCode != http.StatusForbidden {
		t.Errorf("no module access: %d", r.StatusCode)
	}
	if r := e.post(admin, "/ausgaben", url.Values{"name": {"Allein"}}); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("group without others: %d", r.StatusCode)
	}
	r := e.post(admin, "/ausgaben", url.Values{"name": {"Wohnung"}, "person": {c.kimID}})
	c.g = r.Header.Get("Location")
	if r.StatusCode != http.StatusSeeOther || !strings.HasPrefix(c.g, "/ausgaben/") {
		t.Fatalf("create: %d %s", r.StatusCode, c.g)
	}
	c.strangers(t)
	ok := c.refusesBadInput(t)
	c.settles(t, ok)
	c.members(t)
	c.versions(t, ok)
	c.recurring(t)
	c.importSplitwise(t)
}

// agCase is the setting of TestAusgaben: the admin, Kim (member), Mia
// (module access, no member at first) and their group.
type agCase struct {
	e                 *env
	admin, kim, mia   *http.Client
	kimID, miaID, aid string
	g                 string // the group's path
}

// strangers: Mia may use the module but is no member.
func (c *agCase) strangers(t *testing.T) {
	t.Helper()
	// Mia has access to the module but is no member.
	if r, body := c.e.get(c.mia, "/ausgaben"); r.StatusCode != 200 || strings.Contains(body, "Wohnung") {
		t.Errorf("mia's list shows the group: %d", r.StatusCode)
	}
	if r, _ := c.e.get(c.mia, c.g); r.StatusCode != http.StatusNotFound {
		t.Errorf("mia opens: %d", r.StatusCode)
	}
	if r := c.e.post(c.mia, c.g+"/eintraege", url.Values{"art": {"ausgabe"}}); r.StatusCode != http.StatusNotFound {
		t.Errorf("mia posts: %d", r.StatusCode)
	}
}

// refusesBadInput: unexpected input is refused, never guessed; it returns a valid expense form.
func (c *agCase) refusesBadInput(t *testing.T) url.Values {
	t.Helper()
	// Unexpected input is refused, never guessed.
	base := url.Values{"art": {"ausgabe"}, "date": {"2026-01-10"}, "description": {"Markt"}, "category": {"groceries"}, "amount": {"18.39"}, "currency": {"EUR"}, "paid_by": {c.kimID}}
	for name, mod := range map[string]func(url.Values){
		"sum":      func(v url.Values) { v.Set("aufteilung", "betraege"); v.Set("anteil_"+c.aid, "10") },
		"nobody":   func(v url.Values) { v.Set("aufteilung", "gleich") },
		"stranger": func(v url.Values) { v.Set("aufteilung", "gleich"); v["fuer"] = []string{"nobody"} },
		"amount": func(v url.Values) {
			v.Set("aufteilung", "gleich")
			v["fuer"] = []string{c.aid}
			v.Set("amount", "12.345")
		},
		"currency": func(v url.Values) {
			v.Set("aufteilung", "gleich")
			v["fuer"] = []string{c.aid}
			v.Set("currency", "eur")
		},
		"mode":  func(v url.Values) { v["fuer"] = []string{c.aid} },
		"payer": func(v url.Values) { v.Set("aufteilung", "gleich"); v["fuer"] = []string{c.aid}; v.Set("paid_by", "") },
		"category": func(v url.Values) {
			v.Set("aufteilung", "gleich")
			v["fuer"] = []string{c.aid}
			v.Set("category", "Essen")
		},
		"no cat": func(v url.Values) { v.Set("aufteilung", "gleich"); v["fuer"] = []string{c.aid}; v.Del("category") },
	} {
		v := url.Values{}
		for k, x := range base {
			v[k] = append([]string(nil), x...)
		}
		mod(v)
		if r := c.e.post(c.admin, c.g+"/eintraege", v); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", name, r.StatusCode)
		}
	}
	if r := c.e.post(c.admin, c.g+"/eintraege", url.Values{"art": {"geschenk"}}); r.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown kind: %d", r.StatusCode)
	}
	ok := url.Values{}
	for k, x := range base {
		ok[k] = x
	}
	ok.Set("aufteilung", "gleich")
	ok["fuer"] = []string{c.aid, c.kimID}
	return ok
}

// settles: an expense, its balance, the payment that settles it, the archive and statistics.
func (c *agCase) settles(t *testing.T, ok url.Values) {
	t.Helper()
	if r := c.e.post(c.admin, c.g+"/eintraege", ok); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("expense: %d", r.StatusCode)
	}
	// Kim paid 18.39 for both: the admin owes 9.20.
	_, body := c.e.get(c.kim, c.g)
	if !strings.Contains(body, "9,20 EUR") || !strings.Contains(body, "Als bezahlt erfassen") {
		t.Errorf("balance or settle proposal missing")
	}
	// Settle up: the proposal's payment brings the balance to zero.
	if r := c.e.post(c.admin, c.g+"/eintraege", url.Values{"art": {"zahlung"}, "date": {"2026-01-11"}, "amount": {"9.20"}, "currency": {"EUR"}, "paid_by": {c.aid}, "to": {c.kimID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("payment: %d", r.StatusCode)
	}
	_, body = c.e.get(c.kim, c.g)
	if !strings.Contains(body, "Alles ausgeglichen") {
		t.Error("not settled")
	}
	// Settled entries leave the overview for the archive.
	if !strings.Contains(body, "EUR ausgeglichen am 11.01.2026") || strings.Contains(body, ">Markt<") {
		t.Error("settled entries still on the group page")
	}
	if _, body := c.e.get(c.kim, c.g+"/archiv?waehrung=EUR"); !strings.Contains(body, ">Markt<") {
		t.Error("settled entry missing in the archive")
	}
	if r, _ := c.e.get(c.kim, c.g+"?waehrung=XYZ"); r.StatusCode != http.StatusNotFound {
		t.Errorf("unknown currency filter: %d", r.StatusCode)
	}
	if r, _ := c.e.get(c.kim, c.g+"/statistik?sicht=alle"); r.StatusCode != http.StatusNotFound {
		t.Errorf("unknown view: %d", r.StatusCode)
	}
	if _, body := c.e.get(c.kim, c.g+"/statistik"); !strings.Contains(body, "Essen &amp; Trinken") || !strings.Contains(body, "18,39 EUR") {
		t.Error("statistics without the expense")
	}
}

// members can be added, never removed; others cannot edit.
func (c *agCase) members(t *testing.T) {
	t.Helper()
	// Members can be added, never removed; others cannot edit.
	if r := c.e.post(c.mia, c.g+"/bearbeiten", url.Values{"name": {"Meins"}}); r.StatusCode != http.StatusNotFound {
		t.Errorf("mia edits: %d", r.StatusCode)
	}
	if r := c.e.post(c.kim, c.g+"/bearbeiten", url.Values{"name": {"Wohnung"}, "person": {c.kimID}}); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("adding a member twice: %d", r.StatusCode)
	}
	if r := c.e.post(c.kim, c.g+"/bearbeiten", url.Values{"name": {"Wohnung Basel"}, "person": {c.miaID}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("edit group: %d", r.StatusCode)
	}
	if r, body := c.e.get(c.mia, c.g); r.StatusCode != 200 || !strings.Contains(body, "Wohnung Basel") {
		t.Errorf("new member cannot open: %d", r.StatusCode)
	}
	// A payment to oneself is refused.
	if r := c.e.post(c.admin, c.g+"/eintraege", url.Values{"art": {"zahlung"}, "date": {"2026-01-11"}, "amount": {"1"}, "currency": {"EUR"}, "paid_by": {c.aid}, "to": {c.aid}}); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("self payment: %d", r.StatusCode)
	}
}

// versions: editing with a stale version conflicts; deleting needs the current one.
func (c *agCase) versions(t *testing.T, ok url.Values) {
	t.Helper()
	// Edit with a stale version conflicts; delete needs the current version.
	gid := strings.TrimPrefix(c.g, "/ausgaben/")
	es, _ := c.e.st.Ausgaben().Entries(context.Background(), c.aid, gid)
	exp := es[len(es)-1]
	ok.Set("version", "1")
	ok.Set("description", "Markt Basel")
	if r := c.e.post(c.kim, c.g+"/eintraege/"+exp.ID, ok); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("edit: %d", r.StatusCode)
	}
	if r := c.e.post(c.admin, c.g+"/eintraege/"+exp.ID, ok); r.StatusCode != http.StatusConflict {
		t.Errorf("stale edit: %d", r.StatusCode)
	}
	if r := c.e.post(c.admin, c.g+"/eintraege/"+exp.ID+"/loeschen", url.Values{"version": {"2"}, "confirm": {"1"}}); r.StatusCode != http.StatusSeeOther || flashOf(r) != "Gelöscht." {
		t.Errorf("delete: %d %q", r.StatusCode, flashOf(r))
	}
}

// recurring: an expense that started in the past is booked on opening.
func (c *agCase) recurring(t *testing.T) {
	t.Helper()
	// A recurring expense that started in the past is booked on opening.
	start := time.Now().UTC().AddDate(0, -2, 0)
	start = time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
	if r := c.e.post(c.kim, c.g+"/wiederkehrend", url.Values{"description": {"Miete"}, "category": {"rent"}, "amount": {"1200"}, "currency": {"CHF"}, "paid_by": {c.kimID},
		"aufteilung": {"gleich"}, "fuer": {c.aid, c.kimID}, "next": {start.Format(time.DateOnly)}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("recurring: %d", r.StatusCode)
	}
	c.e.get(c.admin, c.g)
	es, _ := c.e.st.Ausgaben().Entries(context.Background(), c.aid, strings.TrimPrefix(c.g, "/ausgaben/"))
	n := 0
	for _, x := range es {
		if x.RecurringID != "" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("booked %d months, want 3", n)
	}

}

// importSplitwise imports into a fresh group only.
func (c *agCase) importSplitwise(t *testing.T) {
	t.Helper()
	// Import into a fresh group; the group with entries refuses it.
	r := c.e.post(c.kim, "/ausgaben", url.Values{"name": {"Ferien"}, "person": {c.aid}})
	g2 := r.Header.Get("Location")
	csv := "Date,Description,Category,Cost,Currency,Kim K,Admin A\n\n2026-01-02,Brot,Groceries,4.00,EUR,2.00,-2.00\n\n2026-03-01,Total balance, , ,EUR,2.00,-2.00\n"
	names := map[string]string{"name_" + c.kimID: "Kim K", "name_" + c.aid: "Admin A"}
	if r := c.e.upload(c.kim, g2+"/import", names, strings.Replace(csv, "-2.00\n\n2026", "-1.00\n\n2026", 1)); !strings.HasPrefix(flashOf(r), "Import abgebrochen, nichts gespeichert") {
		t.Errorf("bad file: %q", flashOf(r))
	}
	if r := c.e.upload(c.kim, g2+"/import", names, csv); flashOf(r) != "1 Einträge importiert." {
		t.Errorf("import: %q", flashOf(r))
	}
	if r := c.e.upload(c.kim, g2+"/import", names, csv); !strings.Contains(flashOf(r), "schon Einträge") {
		t.Errorf("second import: %q", flashOf(r))
	}
	if r := c.e.upload(c.mia, g2+"/import", names, csv); r.StatusCode != http.StatusNotFound {
		t.Errorf("mia imports: %d", r.StatusCode)
	}
	kimAcc, _ := c.e.st.Accounts().Get(context.Background(), c.kimID)
	_, es, err := (&ausgaben.Service{Repo: c.e.st.Ausgaben(), Accounts: c.e.st.Accounts()}).Load(context.Background(), kimAcc, strings.TrimPrefix(g2, "/ausgaben/"))
	if err != nil || len(es) != 1 || es[0].PaidBy != c.kimID {
		t.Fatalf("imported: %+v %v", es, err)
	}
}

// TestAusgabenChanges: marks of what the others changed since the last
// visit, the hint, the count in the list, versions and deleted entries.
func TestAusgabenChanges(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	var clock atomic.Int64
	clock.Store(time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC).UnixNano())
	tick := func(d time.Duration) { clock.Add(int64(d)) }
	e.web.Ausgaben.Now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	admin := e.loginAdmin()
	kim, kimID := e.agLogin(admin, "kim@example.org", "ausgaben")
	aid := adminID(e)
	g := e.post(admin, "/ausgaben", url.Values{"name": {"WG"}, "person": {kimID}}).Header.Get("Location")
	gid := strings.TrimPrefix(g, "/ausgaben/")
	c := &agChangesCase{e: e, admin: admin, kim: kim, kimID: kimID, aid: aid, g: g, gid: gid, tick: tick}
	c.expense(t, admin, g+"/eintraege", "", "Kino", "45,45")
	c.expense(t, admin, g+"/eintraege", "", "Tankstelle", "62")
	es, _ := e.st.Ausgaben().Entries(context.Background(), aid, gid)
	kino, tank := es[1], es[0]
	if es[1].Description != "Kino" {
		kino, tank = es[0], es[1]
	}
	tick(time.Hour)
	if _, body := e.get(admin, g); strings.Contains(body, "Seit deinem letzten Besuch") || strings.Contains(body, "ag-pill") {
		t.Error("own entries marked")
	}

	c.kino, c.tank = kino, tank
	c.kimChanges(t)
	c.visits(t)
	c.versions(t)
}

// expense saves an expense of the admin for both at path (version "" for a new one).
func (c *agChangesCase) expense(t *testing.T, cl *http.Client, path, version, desc, amount string) {
	t.Helper()
	v := url.Values{"art": {"ausgabe"}, "date": {"2026-03-01"}, "description": {desc}, "category": {"movies"}, "amount": {amount}, "currency": {"EUR"},
		"paid_by": {c.aid}, "aufteilung": {"gleich"}, "fuer": {c.aid, c.kimID}}
	if version != "" {
		v.Set("version", version)
	}
	if r := c.e.post(cl, path, v); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("%s: %d", desc, r.StatusCode)
	}
}

// agChangesCase is the setting of TestAusgabenChanges: the admin and Kim
// share a group; the service runs on a clock the test moves (tick).
type agChangesCase struct {
	e                  *env
	admin, kim         *http.Client
	kimID, aid, g, gid string
	tick               func(time.Duration)
	kino, tank         ausgaben.Entry
}

// kimChanges: Kim changes, deletes and adds; the admin sees it marked.
func (c *agChangesCase) kimChanges(t *testing.T) {
	t.Helper()
	// Kim changes the cinema, deletes the petrol station and adds one.
	c.tick(time.Hour)
	c.expense(t, c.kim, c.g+"/eintraege/"+c.kino.ID, "1", "Kino", "54,45")
	if r := c.e.post(c.kim, c.g+"/eintraege/"+c.tank.ID+"/loeschen", url.Values{"version": {"1"}, "confirm": {"1"}}); r.StatusCode != http.StatusSeeOther {
		t.Fatalf("delete: %d", r.StatusCode)
	}
	c.expense(t, c.kim, c.g+"/eintraege", "", "Pizza", "30")

	c.tick(time.Hour)
	if _, body := c.e.get(c.admin, "/ausgaben"); !strings.Contains(body, "3 Änderungen seit deinem letzten Besuch") {
		t.Error("list without count")
	}
	_, body := c.e.get(c.admin, c.g)
	wantAll(t, "group page", body,
		"Seit deinem letzten Besuch</b> (Mo 02.03., 09:00): 3 Einträge (1 neu, 1 geändert, 1 gelöscht), von kim",
		"Betrag <del>45,45 EUR</del> → <ins>54,45 EUR</ins>",
		`<span class="ag-pill ag-k-geloescht">gelöscht</span>`,
		`<s>Tankstelle</s>`,
		`<span class="ag-pill ag-k-neu">neu</span>`,
		"kim, Mo 02.03., 10:00",
		// Kino +4,50 (the admin paid more), Tankstelle −31,00, Pizza +15,00.
		`dein Saldo <b class="neg">−11,50 EUR</b>`,
		`href="/ausgaben/`+c.gid+`/archiv?zeigen=geloescht">Gelöschte</a>`,
	)
}

// visits: own changes are never marked; reloads within a visit keep the marks, the worker's background request is no visit.
func (c *agChangesCase) visits(t *testing.T) {
	t.Helper()
	// Kim sees none of her own changes.
	if _, body := c.e.get(c.kim, c.g); strings.Contains(body, "ag-pill") {
		t.Error("kim sees her own changes marked")
	}
	// Reloading within the visit keeps the marks; the worker renewing its
	// copy is no visit at all.
	c.tick(10 * time.Minute)
	if _, body := c.e.get(c.admin, c.g); !strings.Contains(body, "Seit deinem letzten Besuch") {
		t.Error("marks gone on reload")
	}
	before, _ := c.e.st.Ausgaben().Visit(context.Background(), c.aid, c.gid)
	c.tick(2 * time.Hour)
	req, _ := http.NewRequest(http.MethodGet, c.e.srv.URL+c.g, nil)
	req.Header.Set("Allmend-Hintergrund", "1")
	if r, err := c.admin.Do(req); err != nil || r.StatusCode != 200 {
		t.Fatalf("background: %v", err)
	}
	if after, _ := c.e.st.Ausgaben().Visit(context.Background(), c.aid, c.gid); after != before {
		t.Errorf("background request moved the visit: %+v → %+v", before, after)
	}
	// The next visit: seen.
	if _, body := c.e.get(c.admin, c.g); strings.Contains(body, "Seit deinem letzten Besuch") || strings.Contains(body, "ag-pill") {
		t.Error("marks after the next visit")
	}

}

// versions: the entry page lists the versions; a deleted entry stays readable and cannot be changed.
func (c *agChangesCase) versions(t *testing.T) {
	t.Helper()
	// The entry page lists the versions; a deleted entry stays readable.
	if _, body := c.e.get(c.admin, c.g+"/eintraege/"+c.kino.ID); !strings.Contains(body, "Änderungen (2)") || !strings.Contains(body, "kim hat geändert") {
		t.Error("versions missing")
	}
	r, body := c.e.get(c.admin, c.g+"/eintraege/"+c.tank.ID)
	if r.StatusCode != 200 || !strings.Contains(body, "Gelöschter Eintrag") || !strings.Contains(body, "kim hat gelöscht") || strings.Contains(body, "Speichern") {
		t.Errorf("deleted entry page: %d", r.StatusCode)
	}
	if _, body := c.e.get(c.admin, c.g+"/archiv?zeigen=geloescht"); !strings.Contains(body, "Tankstelle") || strings.Contains(body, "Kino") {
		t.Error("archive of deleted entries")
	}
	if r, _ := c.e.get(c.admin, c.g+"/archiv?zeigen=alles"); r.StatusCode != http.StatusNotFound {
		t.Errorf("unknown view: %d", r.StatusCode)
	}
	// A deleted entry cannot be changed.
	v := url.Values{"art": {"ausgabe"}, "version": {"2"}, "date": {"2026-03-01"}, "description": {"x"}, "category": {"movies"}, "amount": {"1"}, "currency": {"EUR"},
		"paid_by": {c.aid}, "aufteilung": {"gleich"}, "fuer": {c.aid}}
	if r := c.e.post(c.admin, c.g+"/eintraege/"+c.tank.ID, v); r.StatusCode != http.StatusNotFound {
		t.Errorf("save deleted: %d", r.StatusCode)
	}
}
