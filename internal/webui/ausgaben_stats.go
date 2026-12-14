package webui

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
)

// agOpt is one choice of a segmented filter (a link keeping the others).
type agOpt struct {
	Label, Href string
	Current     bool
}

// agSlice is a main category in the donut and its legend.
type agSlice struct {
	Main   ausgaben.Main
	Amount int64
	Share  float64 // of the total, 0–1
	Dash   string  // stroke-dasharray of the ring segment (circumference 100)
	Offset string  // stroke-dashoffset
	Href   string  // selects it for the breakdown
	Chosen bool
}

// agSubRow is a subcategory in the breakdown of the chosen main category.
type agSubRow struct {
	Cat    agCat
	Amount int64
	Width  string // bar length in % of the biggest
}

type agStatsData struct {
	Group                     ausgaben.Group
	Years, Views, Currencies  []agOpt
	Currency, YearLabel, View string
	Total                     int64
	Slices                    []agSlice
	Chosen                    *agSlice
	Subs                      []agSubRow
}

func f3(f float64) string { return strconv.FormatFloat(f, 'f', 3, 64) }

// agStats shows the expenses of a group by category: one currency, one year
// or all, the group total or the viewer's own share.
func (s *Server) agStats(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, entries, err := s.Ausgaben.Load(r.Context(), a, r.PathValue("g"))
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	curs, years := expenseOptions(entries)
	q, ok := s.agStatsQuery(r.URL.Query(), curs, years)
	if !ok {
		s.status(w, r, http.StatusNotFound)
		return
	}
	q.base = pathAusgaben + g.ID + "/statistik"
	d := agStatsData{Group: g, Currency: q.cur, View: q.view, YearLabel: q.year}
	d.options(q, curs, years)
	viewer, y := "", q.year
	if q.view == "ich" {
		viewer = a.ID
	}
	if y == "alle" {
		y = ""
	}
	bySub := ausgaben.Spending(entries, q.cur, y, viewer)
	d.addSlices(bySub, q)
	d.addSubs(bySub)
	s.agPage(w, r, http.StatusOK, "stats", "Statistik", "", d)
}

// expenseOptions are the currencies (sorted) and years (newest first) of
// the expenses.
func expenseOptions(entries []ausgaben.Entry) (curs, years []string) {
	for _, e := range entries {
		if e.Kind != ausgaben.Expense {
			continue
		}
		if !slices.Contains(curs, e.Currency) {
			curs = append(curs, e.Currency)
		}
		if y := e.Date[:4]; !slices.Contains(years, y) {
			years = append(years, y)
		}
	}
	slices.Sort(curs)
	slices.Sort(years)
	slices.Reverse(years)
	return curs, years
}

// agStatsFilter is the statistics page's choice: currency, year ("alle"
// for all), view ("gruppe" or "ich") and main category for the breakdown.
type agStatsFilter struct {
	cur, year, view, main string
	base                  string // the page's path
}

// agStatsQuery reads the filter with its defaults; false for an unknown value.
func (s *Server) agStatsQuery(q url.Values, curs, years []string) (agStatsFilter, bool) {
	f := agStatsFilter{cur: q.Get("waehrung"), year: q.Get("jahr"), view: cmp.Or(q.Get("sicht"), "gruppe"), main: q.Get("bereich")}
	if f.cur == "" && len(curs) > 0 {
		f.cur = curs[0]
		if slices.Contains(curs, s.BaseCurrency) {
			f.cur = s.BaseCurrency
		}
	}
	if f.year == "" && len(years) > 0 {
		f.year = years[0]
	}
	_, mainOK := ausgaben.MainByKey(f.main)
	switch {
	case len(curs) > 0 && !slices.Contains(curs, f.cur),
		f.year != "alle" && len(years) > 0 && !slices.Contains(years, f.year),
		f.view != "gruppe" && f.view != "ich",
		f.main != "" && !mainOK:
		return f, false
	}
	return f, true
}

// link is the page with k set to val; another choice drops the breakdown.
func (f agStatsFilter) link(k, val string) string {
	p := url.Values{"waehrung": {f.cur}, "jahr": {f.year}, "sicht": {f.view}, "bereich": {f.main}}
	p.Set(k, val)
	if k != "bereich" {
		p.Del("bereich")
	}
	for _, key := range []string{"waehrung", "jahr", "sicht", "bereich"} {
		if p.Get(key) == "" {
			p.Del(key)
		}
	}
	return f.base + "?" + p.Encode()
}

// options sets the year, view and currency choices.
func (d *agStatsData) options(f agStatsFilter, curs, years []string) {
	if f.year == "alle" {
		d.YearLabel = "alle Jahre"
	}
	for _, y := range years {
		d.Years = append(d.Years, agOpt{y, f.link("jahr", y), y == f.year})
	}
	d.Years = append(d.Years, agOpt{"Alle", f.link("jahr", "alle"), f.year == "alle"})
	d.Views = []agOpt{{"Gruppe", f.link("sicht", "gruppe"), f.view == "gruppe"}, {"Mein Anteil", f.link("sicht", "ich"), f.view == "ich"}}
	for _, c := range curs {
		d.Currencies = append(d.Currencies, agOpt{c, f.link("waehrung", c), c == f.cur})
	}
}

// addSlices sums the main categories into the donut, biggest first; the
// chosen one (or the biggest) gets the breakdown.
func (d *agStatsData) addSlices(bySub map[string]int64, f agStatsFilter) {
	for _, m := range ausgaben.Mains {
		var sum int64
		for _, sub := range m.Subs {
			sum += bySub[sub.Key]
		}
		if sum > 0 {
			d.Slices = append(d.Slices, agSlice{Main: m, Amount: sum, Href: f.link("bereich", m.Key) + "#aufteilung"})
			d.Total += sum
		}
	}
	slices.SortStableFunc(d.Slices, func(x, y agSlice) int { return cmp.Compare(y.Amount, x.Amount) })
	var done float64
	for i := range d.Slices {
		sl := &d.Slices[i]
		sl.Share = float64(sl.Amount) / float64(d.Total)
		p := sl.Share * 100
		sl.Dash, sl.Offset = f3(p)+" "+f3(100-p), f3(25-done)
		done += p
		if sl.Main.Key == f.main || (f.main == "" && i == 0) {
			sl.Chosen = true
			d.Chosen = sl
		}
	}
}

// addSubs breaks the chosen main category down into its subcategories.
func (d *agStatsData) addSubs(bySub map[string]int64) {
	if d.Chosen == nil {
		return
	}
	var top int64
	for _, sub := range d.Chosen.Main.Subs {
		top = max(top, bySub[sub.Key])
	}
	for _, sub := range d.Chosen.Main.Subs {
		if n := bySub[sub.Key]; n > 0 {
			d.Subs = append(d.Subs, agSubRow{Cat: agCatOf(sub.Key), Amount: n, Width: f3(float64(n) / float64(top) * 100)})
		}
	}
	slices.SortStableFunc(d.Subs, func(x, y agSubRow) int { return cmp.Compare(y.Amount, x.Amount) })
}
