package webui

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/commute"
)

func (s *Server) arbeitswegeRoutes(mux *http.ServeMux) {
	m := func(h func(http.ResponseWriter, *http.Request, account.Account)) http.Handler {
		return s.Module(account.Arbeitswege, h)
	}
	mux.Handle("GET /arbeitswege", m(s.awOverview))
	mux.Handle("GET /arbeitswege/neu", m(s.awNew))
	mux.Handle("POST /arbeitswege", m(s.awCreate))
	mux.Handle("GET /arbeitswege/{jahr}/bearbeiten", m(s.awEdit))
	mux.Handle("POST /arbeitswege/{jahr}", m(s.awSave))
	mux.Handle("POST /arbeitswege/{jahr}/loeschen", m(s.awDelete))
}

// Row labels and accessors of the month table, in display order.
// awRows are the kinds of day; Short is the row label on phones.
var awRows = []struct {
	Key, Label, Short string
	get               func(*commute.Month) *float64
}{
	{"workdays", "Arbeitstage", "Arb.", func(m *commute.Month) *float64 { return &m.Workdays }},
	{"holidays", "Urlaub", "Url.", func(m *commute.Month) *float64 { return &m.Holidays }},
	{"kurs", "Kurs", "Kurs", func(m *commute.Month) *float64 { return &m.Kurs }},
	{"kompensation", "Kompensation", "Komp.", func(m *commute.Month) *float64 { return &m.Kompensation }},
	{"unfall", "Unfall", "Unf.", func(m *commute.Month) *float64 { return &m.Unfall }},
	{"krank", "Krank", "Krank", func(m *commute.Month) *float64 { return &m.Krank }},
	{"bike", "Velo", "Velo", func(m *commute.Month) *float64 { return &m.Bike }},
	{"car_train", "Auto/Zug", "A/Z", func(m *commute.Month) *float64 { return &m.CarTrain }},
	{"ho", "Homeoffice", "HO", func(m *commute.Month) *float64 { return &m.HomeOffice }},
}

var monthShort = [...]string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"}

type awRow struct {
	Key, Label, Short string
	Values            []float64 // 12 months
	Total             float64
}

type awPerson struct {
	ID, Name string
	Current  bool
}

type awData struct {
	People   []awPerson
	Person   string // display name of the shown owner
	PersonID string
	Own      bool
	Years    []int
	Selected int
	View     *commute.View
	Rows     []awRow
	Months   []string
	// form
	Y       commute.Year
	IsNew   bool
	Statute [2]float64
	Month   int      // month shown first on phones (0-based)
	Checked [12]bool // accounted days equal workdays, per month
}

// awErr shows 404 for an unknown or unreadable year, else fails.
func (s *Server) awErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, commute.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	s.fail(w, r, err)
}

// awPeople lists whose Arbeitswege a may read; name is current's, "" if a may not.
func (s *Server) awPeople(r *http.Request, a account.Account, current string) ([]awPerson, string, error) {
	return s.readers(r, a, account.Arbeitswege, current)
}

// readers lists the accounts whose data in module m a may read (data
// scope); name is current's, "" if a may not read current's data.
func (s *Server) readers(r *http.Request, a account.Account, m account.Module, current string) ([]awPerson, string, error) {
	all, err := s.Accounts.Readable(r.Context(), a, m)
	if err != nil {
		return nil, "", err
	}
	out := make([]awPerson, 0, len(all))
	name := ""
	for _, c := range all {
		out = append(out, awPerson{c.ID, c.DisplayName(), c.ID == current})
		if c.ID == current {
			name = c.DisplayName()
		}
	}
	return out, name, nil
}

// setYear shows year y: computed values and one row per kind of day.
func (d *awData) setYear(y commute.Year) {
	v := commute.Compute(y)
	d.View = &v
	for _, row := range awRows {
		ar := awRow{Key: row.Key, Label: row.Label, Short: row.Short}
		for i := range y.Months {
			ar.Values = append(ar.Values, *row.get(&y.Months[i]))
		}
		ar.Total = *row.get(&v.Totals)
		d.Rows = append(d.Rows, ar)
	}
}

func (s *Server) awOverview(w http.ResponseWriter, r *http.Request, a account.Account) {
	owner := r.URL.Query().Get("person")
	if owner == "" {
		owner = a.ID
	}
	people, name, err := s.awPeople(r, a, owner)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if name == "" {
		s.status(w, r, http.StatusNotFound)
		return
	}
	years, err := s.Commute.Years(r.Context(), a, owner)
	if err != nil {
		s.awErr(w, r, err)
		return
	}
	d := awData{People: people, Person: name, PersonID: owner, Own: owner == a.ID, Years: years, Months: monthShort[:]}
	if len(years) > 0 {
		var ok bool
		if d.Selected, ok = yearParam(r, years); !ok {
			s.status(w, r, http.StatusNotFound)
			return
		}
		y, err := s.Commute.Year(r.Context(), a, owner, d.Selected)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		d.setYear(y)
	}
	s.render(w, r, http.StatusOK, "arbeitswege/overview", Page{Title: "Arbeitswege", Module: account.Arbeitswege, Data: d})
}

func (s *Server) awNew(w http.ResponseWriter, r *http.Request, a account.Account) {
	y, err := s.Commute.Draft(r.Context(), a, time.Now().In(s.Location).Year())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.awForm(w, r, http.StatusOK, y, true, "")
}

func (s *Server) awForm(w http.ResponseWriter, r *http.Request, status int, y commute.Year, isNew bool, errMsg string) {
	low, high := commute.StatutoryRates(y.Year)
	rows := make([]awRow, 0, len(awRows))
	for _, row := range awRows {
		ar := awRow{Key: row.Key, Label: row.Label, Short: row.Short}
		for i := range y.Months {
			ar.Values = append(ar.Values, *row.get(&y.Months[i]))
		}
		rows = append(rows, ar)
	}
	now := time.Now().In(s.Location)
	month := 0
	if y.Year == now.Year() {
		month = int(now.Month()) - 1
	}
	checked := [12]bool{}
	for i, d := range commute.Compute(y).Derived {
		checked[i] = d.Check
	}
	title := "Neues Jahr"
	if !isNew {
		title = fmt.Sprintf("%d bearbeiten", y.Year)
	}
	s.render(w, r, status, "arbeitswege/form", Page{Title: title, Module: account.Arbeitswege, Error: errMsg,
		Data: awData{Y: y, IsNew: isNew, Rows: rows, Months: monthShort[:], Statute: [2]float64{low, high}, Month: month, Checked: checked}})
}

// awParse reads the year form strictly; problems are listed in German.
func awParse(r *http.Request) (commute.Year, int, []string) {
	var y commute.Year
	p := &awFields{r: r}
	year, err := strconv.Atoi(r.PostFormValue("year"))
	if err != nil || year < 1900 || year > 2200 {
		p.probs = append(p.probs, "Jahr fehlt oder ist ungültig")
	}
	y.Year = year
	base, _ := strconv.Atoi(r.PostFormValue("base"))
	p.set(&y.CarDistKm, "car_dist_km", "Distanz Auto", 500)
	p.set(&y.TrainDistKm, "train_dist_km", "Distanz Zug", 500)
	p.set(&y.BikeDistKm, "bike_dist_km", "Distanz Velo", 500)
	y.RateLowCents = p.num("rate_low_cents", "Satz bis Grenze", 200, true)
	y.RateHighCents = p.num("rate_high_cents", "Satz ab Grenze", 200, true)
	y.ThresholdKm = p.num("threshold_km", "Grenze", 500, true)
	if (y.RateLowCents == nil) != (y.RateHighCents == nil) {
		p.probs = append(p.probs, "Beide Sätze angeben oder beide leer lassen (gesetzlicher Satz)")
	}
	for i := range y.Months {
		for _, row := range awRows {
			p.set(row.get(&y.Months[i]), fmt.Sprintf("%s_%d", row.Key, i), row.Label+" "+monthShort[i], 31)
		}
	}
	return y, base, p.probs
}

// awFields reads numbers of the year form and collects the problems.
type awFields struct {
	r     *http.Request
	probs []string
}

// num reads field name as a number from 0 to hi (a comma counts as the
// decimal point). Empty is nil if opt, else 0; invalid is nil and a problem.
func (p *awFields) num(name, label string, hi float64, opt bool) *float64 {
	raw := strings.TrimSpace(strings.ReplaceAll(p.r.PostFormValue(name), ",", "."))
	if raw == "" && opt {
		return nil
	}
	if raw == "" {
		v := 0.0
		return &v
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 || v > hi {
		p.probs = append(p.probs, fmt.Sprintf("%s: %q ist keine Zahl zwischen %g und %g", label, raw, 0.0, hi))
		return nil
	}
	return &v
}

// set reads a required number into dst; dst stays as is when invalid.
func (p *awFields) set(dst *float64, name, label string, hi float64) {
	if v := p.num(name, label, hi, false); v != nil {
		*dst = *v
	}
}

func (s *Server) awCreate(w http.ResponseWriter, r *http.Request, a account.Account) {
	y, _, probs := awParse(r)
	if len(probs) > 0 {
		s.awForm(w, r, http.StatusUnprocessableEntity, y, true, strings.Join(probs, ". ")+".")
		return
	}
	y, err := s.Commute.Create(r.Context(), a, y)
	if errors.Is(err, commute.ErrExists) {
		s.awForm(w, r, http.StatusUnprocessableEntity, y, true, fmt.Sprintf("Das Jahr %d gibt es schon.", y.Year))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, fmt.Sprintf("/arbeitswege?jahr=%d", y.Year), fmt.Sprintf("%d angelegt.", y.Year))
}

func (s *Server) awYear(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("jahr"))
	if err != nil {
		s.status(w, r, http.StatusNotFound)
		return 0, false
	}
	return n, true
}

func (s *Server) awEdit(w http.ResponseWriter, r *http.Request, a account.Account) {
	n, ok := s.awYear(w, r)
	if !ok {
		return
	}
	y, err := s.Commute.Year(r.Context(), a, a.ID, n)
	if errors.Is(err, commute.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.awForm(w, r, http.StatusOK, y, false, "")
}

func (s *Server) awSave(w http.ResponseWriter, r *http.Request, a account.Account) {
	n, ok := s.awYear(w, r)
	if !ok {
		return
	}
	y, base, probs := awParse(r)
	if y.Year != n {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	y.Version = base
	if len(probs) > 0 {
		s.awForm(w, r, http.StatusUnprocessableEntity, y, false, strings.Join(probs, ". ")+".")
		return
	}
	saved, err := s.Commute.Save(r.Context(), a, y, base)
	switch {
	case errors.Is(err, commute.ErrConflict):
		y.Version = saved.Version
		s.awForm(w, r, http.StatusConflict, y, false, "Das Jahr wurde inzwischen anderswo geändert. Deine Eingaben stehen noch im Formular – prüfe sie und speichere nochmals.")
		return
	case errors.Is(err, commute.ErrNotFound):
		s.status(w, r, http.StatusNotFound)
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, fmt.Sprintf("/arbeitswege?jahr=%d", n), "Gespeichert.")
}

func (s *Server) awDelete(w http.ResponseWriter, r *http.Request, a account.Account) {
	n, ok := s.awYear(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "1" {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	err := s.Commute.Delete(r.Context(), a, n)
	if errors.Is(err, commute.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, "/arbeitswege", fmt.Sprintf("%d gelöscht.", n))
}
