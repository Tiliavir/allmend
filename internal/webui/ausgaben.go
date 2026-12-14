package webui

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/ausgaben"
)

// maxSplitwiseUpload limits a Splitwise CSV upload.
const maxSplitwiseUpload = 10 << 20

func (s *Server) ausgabenRoutes(mux *http.ServeMux) {
	m := func(h func(http.ResponseWriter, *http.Request, account.Account)) http.Handler {
		return s.Module(account.Ausgaben, h)
	}
	mux.Handle("GET /ausgaben", m(s.agList))
	mux.Handle("POST /ausgaben", m(s.agCreateGroup))
	mux.Handle("GET /ausgaben/{g}", m(s.agGroup))
	mux.Handle("GET /ausgaben/{g}/bearbeiten", m(s.agEditGroup))
	mux.Handle("POST /ausgaben/{g}/bearbeiten", m(s.agSaveGroup))
	mux.Handle("GET /ausgaben/{g}/archiv", m(s.agArchive))
	mux.Handle("GET /ausgaben/{g}/statistik", m(s.agStats))
	mux.Handle("GET /ausgaben/{g}/neu", m(s.agNew))
	mux.Handle("POST /ausgaben/{g}/eintraege", m(s.agSave))
	mux.Handle("GET /ausgaben/{g}/eintraege/{e}", m(s.agEdit))
	mux.Handle("POST /ausgaben/{g}/eintraege/{e}", m(s.agSave))
	mux.Handle("POST /ausgaben/{g}/eintraege/{e}/loeschen", m(s.agDelete))
	mux.Handle("GET /ausgaben/{g}/wiederkehrend/neu", m(s.agRecNew))
	mux.Handle("POST /ausgaben/{g}/wiederkehrend", m(s.agRecSave))
	mux.Handle("GET /ausgaben/{g}/wiederkehrend/{r}", m(s.agRecEdit))
	mux.Handle("POST /ausgaben/{g}/wiederkehrend/{r}", m(s.agRecSave))
	mux.Handle("POST /ausgaben/{g}/wiederkehrend/{r}/loeschen", m(s.agRecDelete))
	mux.Handle("POST /ausgaben/{g}/import", m(s.agImport))
}

func (s *Server) agPage(w http.ResponseWriter, r *http.Request, status int, name, title, errMsg string, d any) {
	p := Page{Title: title, Module: account.Ausgaben, Error: errMsg, Data: d}
	if name == "entry_form" || name == "recurring_form" {
		p.Scripts = []Script{{Src: "/static/ausgaben.js", Module: true}} // category search
	}
	s.render(w, r, status, "ausgaben/"+name, p)
}

func (s *Server) agErr(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ausgaben.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	s.fail(w, r, err)
}

func agProblems(err error) string {
	var inv *ausgaben.InvalidError
	if errors.As(err, &inv) {
		return strings.Join(inv.Problems, ". ") + "."
	}
	return ""
}

// agPerson is an account as shown in the module.
type agPerson struct {
	ID, Name string
	Me       bool
}

// agPeople names the members of g (disabled accounts keep their name).
func (s *Server) agPeople(r *http.Request, a account.Account, g ausgaben.Group) ([]agPerson, map[string]string, error) {
	ms, err := s.Ausgaben.Members(r.Context(), a, g)
	if err != nil {
		return nil, nil, err
	}
	out := make([]agPerson, 0, len(ms))
	names := map[string]string{}
	for _, o := range ms {
		out = append(out, agPerson{ID: o.ID, Name: o.DisplayName(), Me: o.ID == a.ID})
		names[o.ID] = o.DisplayName()
	}
	return out, names, nil
}

// ── groups ────────────────────────────────────────────

type agGroupItem struct {
	ausgaben.Group
	People string
	News   int // changed since the viewer's last visit
}

type agListData struct {
	Groups     []agGroupItem
	Candidates []agPerson // who a can add to a new group
	Name       string
	Chosen     map[string]bool
}

func (s *Server) agList(w http.ResponseWriter, r *http.Request, a account.Account) {
	s.agListPage(w, r, a, http.StatusOK, agListData{}, "")
}

func (s *Server) agListPage(w http.ResponseWriter, r *http.Request, a account.Account, status int, d agListData, errMsg string) {
	gs, err := s.Ausgaben.Groups(r.Context(), a)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, g := range gs {
		people, _, err := s.agPeople(r, a, g.Group)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		names := make([]string, 0, len(people))
		for _, p := range people {
			names = append(names, p.Name)
		}
		d.Groups = append(d.Groups, agGroupItem{g.Group, strings.Join(names, ", "), g.News})
	}
	cs, err := s.Ausgaben.Candidates(r.Context(), a, ausgaben.Group{})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, c := range cs {
		d.Candidates = append(d.Candidates, agPerson{ID: c.ID, Name: c.DisplayName()})
	}
	s.agPage(w, r, status, "list", "Ausgaben", errMsg, d)
}

func (s *Server) agCreateGroup(w http.ResponseWriter, r *http.Request, a account.Account) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	members := r.PostForm["person"]
	g, err := s.Ausgaben.CreateGroup(r.Context(), a, name, members)
	if msg := agProblems(err); msg != "" {
		chosen := map[string]bool{}
		for _, m := range members {
			chosen[m] = true
		}
		s.agListPage(w, r, a, http.StatusUnprocessableEntity, agListData{Name: name, Chosen: chosen}, msg)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g.ID, "Gruppe „"+g.Name+"“ angelegt.")
}

// ── edit group ────────────────────────────────────────

type agGroupForm struct {
	Group      ausgaben.Group
	People     []agPerson
	Name       string
	Candidates []agPerson // who can be added
	Chosen     map[string]bool
}

func (s *Server) agEditGroup(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	s.agGroupFormPage(w, r, a, http.StatusOK, agGroupForm{Group: g, People: people, Name: g.Name, Chosen: map[string]bool{}}, "")
}

func (s *Server) agGroupFormPage(w http.ResponseWriter, r *http.Request, a account.Account, status int, f agGroupForm, errMsg string) {
	cs, err := s.Ausgaben.Candidates(r.Context(), a, f.Group)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, c := range cs {
		f.Candidates = append(f.Candidates, agPerson{ID: c.ID, Name: c.DisplayName()})
	}
	s.agPage(w, r, status, "group_form", "Gruppe bearbeiten", errMsg, f)
}

func (s *Server) agSaveGroup(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	add := r.PostForm["person"]
	_, err := s.Ausgaben.EditGroup(r.Context(), a, g.ID, name, add)
	if msg := agProblems(err); msg != "" {
		chosen := map[string]bool{}
		for _, m := range add {
			chosen[m] = true
		}
		s.agGroupFormPage(w, r, a, http.StatusUnprocessableEntity, agGroupForm{Group: g, People: people, Name: name, Chosen: chosen}, msg)
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g.ID, "Gruppe gespeichert.")
}

// ── group page ────────────────────────────────────────

type agRow struct {
	ausgaben.Entry
	agMarks         // changed since the viewer's last visit
	Payer, Receiver string
	For             string // names of the people with a share
	Mine            int64  // effect on the viewer's balance
	Unsplit         bool
}

// Class is the row's CSS class.
func (r agRow) Class() string {
	var c []string
	if r.Kind == ausgaben.Payment {
		c = append(c, "payment")
	}
	if r.Mark != "" {
		c = append(c, "ag-mark", "ag-k-"+string(r.Mark))
	}
	return strings.Join(c, " ")
}

type agBalance struct {
	Currency string
	Nets     []agNet
	Settled  bool
}

type agNet struct {
	Name   string
	Me     bool
	Amount int64
}

type agTransfer struct {
	ausgaben.Transfer
	FromName, ToName string
	Mine             bool // the viewer pays
}

type agRec struct {
	ausgaben.Recurring
	agMarks
	Payer, For string
}

// MarkLabel is the pill text ("beendet" for an ended one).
func (r agRec) MarkLabel() string { return agMarkLabel(r.Mark, true) }

type agGroupData struct {
	Group      ausgaben.Group
	People     []agPerson
	Balances   []agBalance
	Transfers  []agTransfer
	Recurrings []agRec
	Currencies []string // of all entries, sorted
	Currency   string   // filter; "" = all
	Rows       []agRow  // open entries (after the last settled point)
	Settled    []agSettled
	Empty      bool    // no entries at all: offer the import
	Hint       *agHint // what changed since the last visit; nil: nothing
	Deleted    int     // deleted entries (archive)
}

type agSettled struct{ ausgaben.Settled }

// agRowOf prepares entry e for the table as seen by a.
func agRowOf(e ausgaben.Entry, a account.Account, names map[string]string) agRow {
	row := agRow{Entry: e, Payer: names[e.PaidBy], Unsplit: e.PaidBy == ""}
	if e.Kind == ausgaben.Payment {
		row.Receiver = names[e.Receiver()]
	} else {
		row.For = agFor(e.Shares, names)
	}
	if e.PaidBy == a.ID {
		row.Mine += e.Amount
	}
	row.Mine -= e.ShareOf(a.ID)
	return row
}

func (s *Server) agGroup(w http.ResponseWriter, r *http.Request, a account.Account) {
	v, err := s.Ausgaben.Open(r.Context(), a, r.PathValue("g"), ausgaben.GroupQuery{
		Currency: r.URL.Query().Get("waehrung"),
		Visit:    r.Header.Get(hdrBackground) == "", // the worker renewing its copy is no visit
	})
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	people, names, err := s.agPeople(r, a, v.Group)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := agGroupData{Group: v.Group, People: people, Empty: v.Empty, Currencies: v.Currencies, Currency: v.Currency, Deleted: v.Deleted}
	for _, b := range v.Balances {
		ab := agBalance{Currency: b.Currency, Settled: b.Settled()}
		for _, n := range b.Nets {
			ab.Nets = append(ab.Nets, agNet{Name: names[n.AccountID], Me: n.AccountID == a.ID, Amount: n.Amount})
		}
		d.Balances = append(d.Balances, ab)
	}
	for _, t := range v.Transfers {
		d.Transfers = append(d.Transfers, agTransfer{Transfer: t, FromName: names[t.From], ToName: names[t.To], Mine: t.From == a.ID})
	}
	for _, x := range v.Recurrings {
		rec := agRec{Recurring: x.Recurring, Payer: names[x.PaidBy], For: agFor(x.Shares, names)}
		if n := x.News; n != nil {
			rec.agMarks = agMarks{Mark: n.Mark, Who: s.agWho(n.By, n.At, names)}
			if n.Mark == ausgaben.Changed {
				rec.Diff = agRecurringDiff(v.Group, n.Fields, n.Old, n.Now, names)
			}
		}
		d.Recurrings = append(d.Recurrings, rec)
	}
	for _, x := range v.Rows {
		d.Rows = append(d.Rows, s.agMarkedRow(x, a, v.Group, names))
	}
	d.Hint = s.agHintOf(a, v, names)
	for _, st := range v.Settled {
		d.Settled = append(d.Settled, agSettled{Settled: st})
	}
	s.agPage(w, r, http.StatusOK, "group", v.Group.Name, "", d)
}

// agMarkedRow is agRowOf with the marks of the row's news.
func (s *Server) agMarkedRow(x ausgaben.Row, a account.Account, g ausgaben.Group, names map[string]string) agRow {
	row := agRowOf(x.Entry, a, names)
	if x.News != nil {
		row.agMarks = s.agEntryMarks(g, *x.News, names)
	}
	return row
}

// ── archive ───────────────────────────────────────────

type agArchiveData struct {
	Group      ausgaben.Group
	Show       string // "" settled entries, "geloescht" deleted ones
	Currencies []string
	Currency   string
	Years      []string
	Year       string // "" = all
	Rows       []agRow
	Settled    bool // there are settled entries
	Deleted    int  // number of deleted entries
}

// agArchive lists the settled entries (before each currency's last even
// point) or the deleted ones (?zeigen=geloescht, read-only, kept for good),
// filtered by currency and year.
func (s *Server) agArchive(w http.ResponseWriter, r *http.Request, a account.Account) {
	q := r.URL.Query()
	show := q.Get("zeigen")
	if show != "" && show != "geloescht" {
		s.status(w, r, http.StatusNotFound)
		return
	}
	v, err := s.Ausgaben.Archive(r.Context(), a, r.PathValue("g"), ausgaben.ArchiveQuery{
		Deleted: show == "geloescht", Currency: q.Get("waehrung"), Year: q.Get("jahr"),
	})
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	_, names, err := s.agPeople(r, a, v.Group)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := agArchiveData{Group: v.Group, Show: show, Currencies: v.Currencies, Currency: v.Currency, Years: v.Years, Year: v.Year,
		Settled: v.HasSettled, Deleted: v.Deleted}
	for _, x := range v.Rows {
		row := agRowOf(x.Entry, a, names)
		switch {
		case v.ShowDeleted:
			row.agMarks = agMarks{Mark: ausgaben.Deleted, Who: s.agWho(x.News.By, x.News.At, names)}
		case x.News != nil:
			row.agMarks = s.agEntryMarks(v.Group, *x.News, names)
		}
		d.Rows = append(d.Rows, row)
	}
	title := "Ausgeglichene Einträge"
	if v.ShowDeleted {
		title = "Gelöschte Einträge"
	}
	s.agPage(w, r, http.StatusOK, "archive", title, "", d)
}

func agFor(shares []ausgaben.Share, names map[string]string) string {
	out := make([]string, 0, len(shares))
	for _, sh := range shares {
		if sh.Amount > 0 {
			out = append(out, names[sh.AccountID])
		}
	}
	return strings.Join(out, ", ")
}

// ── entry form ────────────────────────────────────────

// agSplit is the "für wen" part of a form as the user filled it in.
type agSplit struct {
	Mode    string            // "gleich" or "betraege"
	For     map[string]bool   // gleich: who shares
	Amounts map[string]string // betraege: raw input per member
}

type agEntryForm struct {
	Group      ausgaben.Group
	People     []agPerson
	E          ausgaben.Entry
	Amount     string // raw
	Split      agSplit
	To         string // payment receiver
	Currencies []string
	Versions   []agVersion // newest first (edit only)
}

func (s *Server) agLoad(w http.ResponseWriter, r *http.Request, a account.Account) (ausgaben.Group, []agPerson, bool) {
	g, err := s.Ausgaben.Group(r.Context(), a, r.PathValue("g"))
	if err != nil {
		s.agErr(w, r, err)
		return g, nil, false
	}
	people, _, err := s.agPeople(r, a, g)
	if err != nil {
		s.fail(w, r, err)
		return g, nil, false
	}
	return g, people, true
}

// agCurrencyList lists the base currency and those used in g so far.
func (s *Server) agCurrencyList(r *http.Request, a account.Account, g ausgaben.Group) ([]string, error) {
	used, err := s.Ausgaben.Currencies(r.Context(), a, g.ID)
	if err != nil {
		return nil, err
	}
	return append([]string{s.BaseCurrency}, slices.DeleteFunc(used, func(c string) bool { return c == s.BaseCurrency })...), nil
}

func (s *Server) agEntryPage(w http.ResponseWriter, r *http.Request, a account.Account, status int, f agEntryForm, errMsg string) {
	var err error
	if f.Currencies, err = s.agCurrencyList(r, a, f.Group); err != nil {
		s.fail(w, r, err)
		return
	}
	title := "Neue Ausgabe"
	switch {
	case f.E.Kind == ausgaben.Payment && f.E.ID == "":
		title = "Neue Zahlung"
	case f.E.Kind == ausgaben.Payment:
		title = "Zahlung bearbeiten"
	case f.E.ID != "":
		title = "Ausgabe bearbeiten"
	}
	s.agPage(w, r, status, "entry_form", title, errMsg, f)
}

func splitOf(g ausgaben.Group, amount int64, payer string, shares []ausgaben.Share) agSplit {
	sp := agSplit{Mode: "gleich", For: map[string]bool{}, Amounts: map[string]string{}}
	for _, sh := range shares {
		sp.For[sh.AccountID] = sh.Amount > 0
		sp.Amounts[sh.AccountID] = moneyInput(sh.Amount)
	}
	if len(shares) > 0 && !ausgaben.IsEqual(g, amount, payer, shares) {
		sp.Mode = "betraege"
	}
	return sp
}

func (s *Server) agNew(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	q := r.URL.Query()
	e := ausgaben.Entry{GroupID: g.ID, Kind: ausgaben.Expense, Date: s.Ausgaben.Today(), Currency: s.BaseCurrency, PaidBy: a.ID}
	f := agEntryForm{Group: g, People: people, Split: agSplit{Mode: "gleich", For: map[string]bool{}, Amounts: map[string]string{}}}
	for _, m := range g.Members {
		f.Split.For[m] = true
	}
	switch q.Get("art") {
	case "", string(ausgaben.Expense):
	case string(ausgaben.Payment):
		// Prefilled from a settle-up proposal; the user confirms the values.
		e.Kind = ausgaben.Payment
		if v := q.Get("von"); g.IsMember(v) {
			e.PaidBy = v
		}
		if v := q.Get("an"); g.IsMember(v) {
			f.To = v
		}
		if v := q.Get("waehrung"); ausgaben.ValidCurrency(v) {
			e.Currency = v
		}
		if n, err := parseMoney(q.Get("betrag")); err == nil {
			f.Amount = moneyInput(n)
		}
	default:
		s.status(w, r, http.StatusBadRequest)
		return
	}
	f.E = e
	s.agEntryPage(w, r, a, http.StatusOK, f, "")
}

func (s *Server) agEdit(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	_, names, err := s.agPeople(r, a, g)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	vs, err := s.Ausgaben.EntryHistory(r.Context(), a, g.ID, r.PathValue("e"))
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	if last := vs[len(vs)-1]; last.Action == ausgaben.Delete {
		s.agPage(w, r, http.StatusOK, "entry_deleted", "Gelöschter Eintrag", "", agDeletedData{
			Group: g, Row: agRowOf(last.Entry, a, names), Who: s.agWho([]string{last.By}, last.At, names), Versions: s.agVersions(g, vs, names),
		})
		return
	}
	e, err := s.Ausgaben.Entry(r.Context(), a, g.ID, r.PathValue("e"))
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	f := agEntryForm{Group: g, People: people, E: e, Amount: moneyInput(e.Amount), To: e.Receiver(), Split: splitOf(g, e.Amount, e.PaidBy, e.Shares),
		Versions: s.agVersions(g, vs, names)}
	if e.PaidBy == "" {
		f.Split.Mode, f.E.PaidBy = "gleich", ""
	}
	s.agEntryPage(w, r, a, http.StatusOK, f, "")
}

// agDeletedData is the read-only page of a deleted entry.
type agDeletedData struct {
	Group    ausgaben.Group
	Row      agRow // the entry as it was deleted
	Who      string
	Versions []agVersion
}

// agParseSplit reads the "für wen" fields; amount is the parsed total.
func agParseSplit(r *http.Request, g ausgaben.Group, amount int64, payer string) (agSplit, []ausgaben.Share, []string) {
	sp := agSplit{Mode: r.PostFormValue("aufteilung"), For: map[string]bool{}, Amounts: map[string]string{}}
	for _, id := range r.PostForm["fuer"] {
		if !g.IsMember(id) {
			return sp, nil, []string{"Unbekannte Person bei „Für wen“"}
		}
		sp.For[id] = true
	}
	for _, m := range g.Members {
		sp.Amounts[m] = r.PostFormValue("anteil_" + m)
	}
	switch sp.Mode {
	case "gleich":
		return sp, ausgaben.Equal(g, amount, payer, sp.chosen(g)), nil
	case "betraege":
		shares, probs := sp.shares(g)
		return sp, shares, probs
	}
	return sp, nil, []string{"Aufteilung wählen"}
}

// chosen are the members ticked for an equal split, in member order.
func (sp agSplit) chosen(g ausgaben.Group) []string {
	var ids []string
	for _, m := range g.Members {
		if sp.For[m] {
			ids = append(ids, m)
		}
	}
	return ids
}

// shares are the amounts entered per member; invalid ones are problems.
func (sp agSplit) shares(g ausgaben.Group) ([]ausgaben.Share, []string) {
	var shares []ausgaben.Share
	var probs []string
	for _, m := range g.Members {
		n, err := parseMoney(sp.Amounts[m])
		if err != nil {
			probs = append(probs, fmt.Sprintf("Anteil „%s“ ist kein gültiger Betrag", sp.Amounts[m]))
			continue
		}
		if n > 0 {
			shares = append(shares, ausgaben.Share{AccountID: m, Amount: n})
		}
	}
	return shares, probs
}

// agEntryOf reads the entry fields of the form; false for an unknown kind
// or a missing version of an existing entry.
func agEntryOf(r *http.Request, g ausgaben.Group) (ausgaben.Entry, bool) {
	e := ausgaben.Entry{
		ID: r.PathValue("e"), GroupID: g.ID, Kind: ausgaben.Kind(r.PostFormValue("art")), Date: r.PostFormValue("date"),
		Description: strings.TrimSpace(r.PostFormValue("description")), Category: strings.TrimSpace(r.PostFormValue("category")),
		Currency: strings.TrimSpace(r.PostFormValue("currency")), PaidBy: r.PostFormValue("paid_by"),
	}
	if e.Kind != ausgaben.Expense && e.Kind != ausgaben.Payment {
		return e, false
	}
	if e.ID == "" {
		return e, true
	}
	v, err := strconv.Atoi(r.PostFormValue("version"))
	e.Version = v
	return e, err == nil
}

// readAmounts sets e's amount and shares (a payment goes to f.To, an
// expense is split as the form says); it returns the problems.
func (f *agEntryForm) readAmounts(r *http.Request, e *ausgaben.Entry) []string {
	var probs []string
	amount, err := parseMoney(f.Amount)
	if err != nil || amount == 0 {
		probs = append(probs, "Betrag fehlt oder ist ungültig")
	}
	e.Amount = amount
	if e.Kind != ausgaben.Payment {
		var p []string
		f.Split, e.Shares, p = agParseSplit(r, f.Group, amount, e.PaidBy)
		return append(probs, p...)
	}
	if f.To != "" {
		e.Shares = []ausgaben.Share{{AccountID: f.To, Amount: amount}}
	}
	return probs
}

func (s *Server) agSave(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	e, ok := agEntryOf(r, g)
	if !ok {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	f := agEntryForm{Group: g, People: people, Amount: r.PostFormValue("amount"), To: r.PostFormValue("to"),
		Split: agSplit{Mode: "gleich", For: map[string]bool{}, Amounts: map[string]string{}}}
	probs := f.readAmounts(r, &e)
	f.E = e
	if len(probs) > 0 {
		s.agEntryPage(w, r, a, http.StatusUnprocessableEntity, f, strings.Join(probs, ". ")+".")
		return
	}
	_, err := s.Ausgaben.SaveEntry(r.Context(), a, e)
	if msg := agProblems(err); msg != "" {
		s.agEntryPage(w, r, a, http.StatusUnprocessableEntity, f, msg)
		return
	}
	if errors.Is(err, ausgaben.ErrConflict) {
		s.agEntryPage(w, r, a, http.StatusConflict, f, "Der Eintrag wurde inzwischen anderswo geändert. Deine Eingaben stehen noch im Formular – lade die Seite neu, um die aktuelle Fassung zu sehen.")
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g.ID, "Gespeichert.")
}

func (s *Server) agDelete(w http.ResponseWriter, r *http.Request, a account.Account) {
	v, err := strconv.Atoi(r.PostFormValue("version"))
	if err != nil || r.PostFormValue("confirm") != "1" {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	g := r.PathValue("g")
	err = s.Ausgaben.DeleteEntry(r.Context(), a, g, r.PathValue("e"), v)
	if errors.Is(err, ausgaben.ErrConflict) {
		s.redirect(w, r, pathAusgaben+g+"/eintraege/"+r.PathValue("e"), "Der Eintrag wurde inzwischen geändert – bitte prüfen und nochmals löschen.")
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g, "Gelöscht.")
}

// ── recurring ─────────────────────────────────────────

type agRecForm struct {
	Group      ausgaben.Group
	People     []agPerson
	R          ausgaben.Recurring
	Amount     string
	Split      agSplit
	Currencies []string
}

func (s *Server) agRecPage(w http.ResponseWriter, r *http.Request, a account.Account, status int, f agRecForm, errMsg string) {
	var err error
	if f.Currencies, err = s.agCurrencyList(r, a, f.Group); err != nil {
		s.fail(w, r, err)
		return
	}
	title := "Neue wiederkehrende Ausgabe"
	if f.R.ID != "" {
		title = "Wiederkehrende Ausgabe bearbeiten"
	}
	s.agPage(w, r, status, "recurring_form", title, errMsg, f)
}

func (s *Server) agRecNew(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	f := agRecForm{Group: g, People: people, R: ausgaben.Recurring{GroupID: g.ID, Currency: s.BaseCurrency, PaidBy: a.ID, Next: s.Ausgaben.Today()},
		Split: agSplit{Mode: "gleich", For: map[string]bool{}, Amounts: map[string]string{}}}
	for _, m := range g.Members {
		f.Split.For[m] = true
	}
	s.agRecPage(w, r, a, http.StatusOK, f, "")
}

func (s *Server) agRecEdit(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	x, err := s.Ausgaben.Recurring(r.Context(), a, g.ID, r.PathValue("r"))
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.agRecPage(w, r, a, http.StatusOK, agRecForm{Group: g, People: people, R: x, Amount: moneyInput(x.Amount), Split: splitOf(g, x.Amount, x.PaidBy, x.Shares)}, "")
}

func (s *Server) agRecSave(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, people, ok := s.agLoad(w, r, a)
	if !ok {
		return
	}
	var probs []string
	x := ausgaben.Recurring{
		ID: r.PathValue("r"), GroupID: g.ID, Description: strings.TrimSpace(r.PostFormValue("description")),
		Category: strings.TrimSpace(r.PostFormValue("category")), Currency: strings.TrimSpace(r.PostFormValue("currency")),
		PaidBy: r.PostFormValue("paid_by"), Next: r.PostFormValue("next"),
	}
	if ausgaben.ValidDate(x.Next) {
		x.Day, _ = strconv.Atoi(x.Next[8:])
	}
	if x.ID != "" {
		v, err := strconv.Atoi(r.PostFormValue("version"))
		if err != nil {
			s.status(w, r, http.StatusBadRequest)
			return
		}
		x.Version = v
	}
	f := agRecForm{Group: g, People: people, Amount: r.PostFormValue("amount")}
	amount, err := parseMoney(f.Amount)
	if err != nil || amount == 0 {
		probs = append(probs, "Betrag fehlt oder ist ungültig")
	}
	x.Amount = amount
	var p []string
	f.Split, x.Shares, p = agParseSplit(r, g, amount, x.PaidBy)
	probs = append(probs, p...)
	f.R = x
	if len(probs) > 0 {
		s.agRecPage(w, r, a, http.StatusUnprocessableEntity, f, strings.Join(probs, ". ")+".")
		return
	}
	_, err = s.Ausgaben.SaveRecurring(r.Context(), a, x)
	if msg := agProblems(err); msg != "" {
		s.agRecPage(w, r, a, http.StatusUnprocessableEntity, f, msg)
		return
	}
	if errors.Is(err, ausgaben.ErrConflict) {
		s.agRecPage(w, r, a, http.StatusConflict, f, "Die wiederkehrende Ausgabe wurde inzwischen geändert oder gebucht. Lade die Seite neu und prüfe deine Eingaben.")
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g.ID, "Gespeichert. Fällige Monate werden beim Öffnen der Gruppe gebucht.")
}

func (s *Server) agRecDelete(w http.ResponseWriter, r *http.Request, a account.Account) {
	v, err := strconv.Atoi(r.PostFormValue("version"))
	if err != nil || r.PostFormValue("confirm") != "1" {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	g := r.PathValue("g")
	err = s.Ausgaben.DeleteRecurring(r.Context(), a, g, r.PathValue("r"), v)
	if errors.Is(err, ausgaben.ErrConflict) {
		s.redirect(w, r, pathAusgaben+g+"/wiederkehrend/"+r.PathValue("r"), "Inzwischen geändert oder gebucht – bitte nochmals beenden.")
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g, "Beendet. Bereits gebuchte Einträge bleiben.")
}

// ── import ────────────────────────────────────────────

func (s *Server) agImport(w http.ResponseWriter, r *http.Request, a account.Account) {
	gid := r.PathValue("g")
	g, err := s.Ausgaben.Group(r.Context(), a, gid)
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSplitwiseUpload)
	f, _, err := r.FormFile("datei")
	if err != nil {
		s.redirect(w, r, pathAusgaben+g.ID, "Keine Datei erhalten (höchstens 10 MB).")
		return
	}
	defer func() { _ = f.Close() }()
	names := map[string]string{}
	for _, m := range g.Members {
		n := strings.TrimSpace(r.PostFormValue("name_" + m))
		if n == "" {
			s.redirect(w, r, pathAusgaben+g.ID, "Import abgebrochen: für jede Person den Namen aus Splitwise angeben.")
			return
		}
		if _, dup := names[n]; dup {
			s.redirect(w, r, pathAusgaben+g.ID, "Import abgebrochen: zwei Personen mit demselben Namen „"+n+"“.")
			return
		}
		names[n] = m
	}
	n, err := s.Ausgaben.Import(r.Context(), a, g.ID, f, names)
	var inv *ausgaben.InvalidError
	if errors.As(err, &inv) {
		// The message travels in a cookie: show the first problems only.
		ps := inv.Problems
		more := ""
		if len(ps) > 8 {
			more = fmt.Sprintf(" … und %d weitere.", len(ps)-8)
			ps = ps[:8]
		}
		s.redirect(w, r, pathAusgaben+g.ID, "Import abgebrochen, nichts gespeichert: "+strings.Join(ps, ". ")+"."+more)
		return
	}
	if errors.Is(err, ausgaben.ErrNotEmpty) {
		s.redirect(w, r, pathAusgaben+g.ID, "Import abgebrochen: die Gruppe hat schon Einträge. Importiere nur in eine neue, leere Gruppe.")
		return
	}
	if err != nil {
		s.agErr(w, r, err)
		return
	}
	s.redirect(w, r, pathAusgaben+g.ID, strconv.Itoa(n)+" Einträge importiert.")
}
