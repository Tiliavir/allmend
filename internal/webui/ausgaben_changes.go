package webui

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
)

// Changes since the last visit (ADR-20261213-ausgaben-changes): marks in
// the lists, a hint on the group page, the versions of an entry and the
// deleted entries in the archive.

// hdrBackground marks a request the service worker makes on its own (it
// renews the copies on the device): it is no visit (see ui/static/sw.js).
const hdrBackground = "Allmend-Hintergrund"

// agDiff is one changed field, old → new, as text.
type agDiff struct{ Label, Old, New string }

// agMarks is what the lists show of a change: the kind of mark, the changed
// fields and who changed it when.
type agMarks struct {
	Mark ausgaben.Mark
	Diff []agDiff
	Who  string
}

// MarkLabel is the pill text.
func (m agMarks) MarkLabel() string { return agMarkLabel(m.Mark, false) }

func agMarkLabel(m ausgaben.Mark, recurring bool) string {
	switch m {
	case ausgaben.New:
		return "neu"
	case ausgaben.Changed:
		return "geändert"
	case ausgaben.Deleted:
		if recurring {
			return "beendet"
		}
		return "gelöscht"
	}
	return ""
}

// agWhen formats a time of a change: "Fr 11.12., 19:02".
func (s *Server) agWhen(t time.Time) string {
	t = t.In(s.Location)
	return weekdays[t.Weekday()][:2] + " " + t.Format("02.01., 15:04")
}

// agWho names who changed something and when.
func (s *Server) agWho(by []string, at time.Time, names map[string]string) string {
	var out []string
	for _, b := range by {
		if b == "" {
			out = append(out, "automatisch gebucht")
		} else {
			out = append(out, names[b])
		}
	}
	return strings.Join(out, ", ") + ", " + s.agWhen(at)
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func agCatName(key string) string {
	if key == "" {
		return "–"
	}
	return agCatOf(key).Name
}

// agShareDiff describes a change of the shares: who shares, or the
// amounts. An equal split that only follows a new amount is no change of
// its own.
func agShareDiff(g ausgaben.Group, kind ausgaben.Kind, old, now ausgaben.Entry, names map[string]string) []agDiff {
	if kind == ausgaben.Payment {
		return []agDiff{{"An", orDash(names[old.Receiver()]), orDash(names[now.Receiver()])}}
	}
	if f, t := agFor(old.Shares, names), agFor(now.Shares, names); f != t {
		return []agDiff{{"Für", orDash(f), orDash(t)}}
	}
	if old.PaidBy != "" && now.PaidBy != "" && ausgaben.IsEqual(g, old.Amount, old.PaidBy, old.Shares) && ausgaben.IsEqual(g, now.Amount, now.PaidBy, now.Shares) {
		return nil
	}
	var out []agDiff
	for _, m := range g.Members {
		if a, b := old.ShareOf(m), now.ShareOf(m); a != b {
			out = append(out, agDiff{"Anteil " + names[m], money(a, old.Currency), money(b, now.Currency)})
		}
	}
	return out
}

// agEntryDiff describes fields of an entry, old → now.
func agEntryDiff(g ausgaben.Group, fields []ausgaben.Field, old, now ausgaben.Entry, names map[string]string) []agDiff {
	var out []agDiff
	for _, f := range fields {
		switch f {
		case ausgaben.FKind:
			out = append(out, agDiff{"Art", agKindName(old.Kind), agKindName(now.Kind)})
		case ausgaben.FDate:
			out = append(out, agDiff{"Datum", dateDE(old.Date), dateDE(now.Date)})
		case ausgaben.FDescription:
			out = append(out, agDiff{"Beschreibung", orDash(old.Description), orDash(now.Description)})
		case ausgaben.FCategory:
			out = append(out, agDiff{"Kategorie", agCatName(old.Category), agCatName(now.Category)})
		case ausgaben.FAmount:
			out = append(out, agDiff{"Betrag", money(old.Amount, old.Currency), money(now.Amount, now.Currency)})
		case ausgaben.FCurrency:
			if !slices.Contains(fields, ausgaben.FAmount) { // the amount shows it
				out = append(out, agDiff{"Währung", old.Currency, now.Currency})
			}
		case ausgaben.FPaidBy:
			out = append(out, agDiff{"Bezahlt", orDash(names[old.PaidBy]), orDash(names[now.PaidBy])})
		case ausgaben.FShares:
			out = append(out, agShareDiff(g, now.Kind, old, now, names)...)
		}
	}
	return out
}

// agRecurringDiff describes fields of a recurring expense, old → now.
func agRecurringDiff(g ausgaben.Group, fields []ausgaben.Field, old, now ausgaben.Recurring, names map[string]string) []agDiff {
	asEntry := func(r ausgaben.Recurring) ausgaben.Entry {
		return ausgaben.Entry{Kind: ausgaben.Expense, Description: r.Description, Category: r.Category, Amount: r.Amount, Currency: r.Currency, PaidBy: r.PaidBy, Shares: r.Shares}
	}
	var entryFields []ausgaben.Field
	var tail []agDiff
	for _, f := range fields {
		switch f {
		case ausgaben.FDay:
			tail = append(tail, agDiff{"Tag", strconv.Itoa(old.Day) + ".", strconv.Itoa(now.Day) + "."})
		case ausgaben.FNext:
			tail = append(tail, agDiff{"Nächste Buchung", dateDE(old.Next), dateDE(now.Next)})
		default:
			entryFields = append(entryFields, f)
		}
	}
	return append(agEntryDiff(g, entryFields, asEntry(old), asEntry(now), names), tail...)
}

func agKindName(k ausgaben.Kind) string {
	if k == ausgaben.Payment {
		return "Zahlung"
	}
	return "Ausgabe"
}

func dateDE(d string) string {
	if len(d) != 10 {
		return d
	}
	return d[8:10] + "." + d[5:7] + "." + d[:4]
}

// agEntryMarks are the marks of entry news.
func (s *Server) agEntryMarks(g ausgaben.Group, n ausgaben.EntryNews, names map[string]string) agMarks {
	m := agMarks{Mark: n.Mark, Who: s.agWho(n.By, n.At, names)}
	if n.Mark == ausgaben.Changed {
		m.Diff = agEntryDiff(g, n.Fields, n.Old, n.Now, names)
	}
	return m
}

// ── hint on the group page ────────────────────────────

// agHint sums up the news of a group for its page.
type agHint struct {
	Since     string
	Summary   string // "3 Einträge (1 neu, 1 geändert, 1 gelöscht) und 1 wiederkehrende Ausgabe"
	By        string
	Effects   []agEffect
	Elsewhere []agLink // changes not in the shown list: other currencies, archive
}

type agEffect struct {
	Currency string
	Amount   int64
}

type agLink struct{ Text, Href string }

// agHintOf sums up n for the group page showing currency cur ("" = all);
// open tells which entries the page lists (the rest is in the archive).
func (s *Server) agHintOf(a account.Account, g ausgaben.Group, n ausgaben.News, cur string, open map[string]bool, names map[string]string) *agHint {
	if n.Len() == 0 {
		return nil
	}
	h := &agHint{Since: s.agWhen(n.Since)}
	count := map[ausgaben.Mark]int{}
	var by []string
	other := map[string]int{}
	archived := 0
	for _, x := range n.Entries {
		count[x.Mark]++
		for _, b := range x.By {
			by = appendUnique(by, b)
		}
		switch {
		case cur != "" && x.Now.Currency != cur:
			other[x.Now.Currency]++
		case x.Mark != ausgaben.Deleted && !open[x.Now.ID]:
			archived++
		}
	}
	for _, x := range n.Recurrings {
		for _, b := range x.By {
			by = appendUnique(by, b)
		}
	}
	var parts []string
	if len(n.Entries) > 0 {
		var kinds []string
		for _, m := range []ausgaben.Mark{ausgaben.New, ausgaben.Changed, ausgaben.Deleted} {
			if count[m] > 0 {
				kinds = append(kinds, strconv.Itoa(count[m])+" "+agMarkLabel(m, false))
			}
		}
		parts = append(parts, plural(len(n.Entries), "Eintrag", "Einträge")+" ("+strings.Join(kinds, ", ")+")")
	}
	if len(n.Recurrings) > 0 {
		parts = append(parts, plural(len(n.Recurrings), "wiederkehrende Ausgabe", "wiederkehrende Ausgaben"))
	}
	h.Summary = strings.Join(parts, " und ")
	var who []string
	for _, b := range by {
		if b == "" {
			who = append(who, "automatisch gebucht")
		} else {
			who = append(who, names[b])
		}
	}
	h.By = strings.Join(who, ", ")
	eff := n.Effect(a.ID)
	for c, v := range eff {
		h.Effects = append(h.Effects, agEffect{c, v})
	}
	slices.SortFunc(h.Effects, func(x, y agEffect) int { return strings.Compare(x.Currency, y.Currency) })
	curs := make([]string, 0, len(other))
	for c := range other {
		curs = append(curs, c)
	}
	slices.Sort(curs)
	for _, c := range curs {
		h.Elsewhere = append(h.Elsewhere, agLink{plural(other[c], "Änderung", "Änderungen") + " in " + c, "/ausgaben/" + g.ID + "?waehrung=" + c})
	}
	if archived > 0 {
		href := "/ausgaben/" + g.ID + "/archiv"
		if cur != "" {
			href += "?waehrung=" + cur
		}
		h.Elsewhere = append(h.Elsewhere, agLink{strconv.Itoa(archived) + " im Archiv", href})
	}
	return h
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func appendUnique(xs []string, x string) []string {
	if !slices.Contains(xs, x) {
		xs = append(xs, x)
	}
	return xs
}

// agVisitAndNews records a's visit (unless the worker renews its copy in
// the background, or count is false) and loads what is new for a.
func (s *Server) agVisitAndNews(r *http.Request, a account.Account, groupID string, count bool) (ausgaben.News, error) {
	v, err := s.Ausgaben.Visit(r.Context(), a, groupID, count && r.Header.Get(hdrBackground) == "")
	if err != nil {
		return ausgaben.News{}, err
	}
	return s.Ausgaben.News(r.Context(), a, groupID, v.SeenAt)
}

// ── versions of one entry ─────────────────────────────

// agVersion is one version of an entry on its page, newest first.
type agVersion struct {
	Version int
	Mark    string // css: neu, geaendert, geloescht, "" (baseline)
	Label   string // "Ben hat geändert"
	When    string
	Diff    []agDiff
	State   string // the whole entry, for created, booked and baseline versions
}

// agVersions describes the versions vs (oldest first) for the entry page.
func (s *Server) agVersions(g ausgaben.Group, vs []ausgaben.EntryVersion, names map[string]string) []agVersion {
	out := make([]agVersion, 0, len(vs))
	for i, v := range vs {
		x := agVersion{Version: v.Version, When: s.agWhen(v.At)}
		who := names[v.By]
		switch v.Action {
		case ausgaben.Baseline:
			x.Label, x.State = "Stand, als das Aufzeichnen begann", agState(v.Entry, names)
		case ausgaben.Create:
			x.Mark, x.Label, x.State = string(ausgaben.New), who+" hat erfasst", agState(v.Entry, names)
		case ausgaben.Booked:
			x.Mark, x.Label, x.State = string(ausgaben.New), "Automatisch gebucht", agState(v.Entry, names)
		case ausgaben.Update:
			x.Mark, x.Label = string(ausgaben.Changed), who+" hat geändert"
			if i > 0 {
				x.Diff = agEntryDiff(g, ausgaben.EntryFields(vs[i-1].Entry, v.Entry), vs[i-1].Entry, v.Entry, names)
			}
		case ausgaben.Delete:
			x.Mark, x.Label = string(ausgaben.Deleted), who+" hat gelöscht"
		}
		out = append(out, x)
	}
	slices.Reverse(out)
	return out
}

// agState is an entry in one line.
func agState(e ausgaben.Entry, names map[string]string) string {
	parts := []string{}
	if e.Description != "" {
		parts = append(parts, e.Description)
	}
	parts = append(parts, dateDE(e.Date), money(e.Amount, e.Currency))
	if e.Category != "" {
		parts = append(parts, agCatName(e.Category))
	}
	switch {
	case e.Kind == ausgaben.Payment:
		parts = append(parts, names[e.PaidBy]+" → "+names[e.Receiver()])
	case e.PaidBy == "":
		parts = append(parts, "nicht geteilt")
	default:
		parts = append(parts, "bezahlt "+names[e.PaidBy], "für "+agFor(e.Shares, names))
	}
	return strings.Join(parts, " · ")
}
