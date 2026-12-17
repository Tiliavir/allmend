package webui

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/schiffe"
)

// hub notifies open game pages (Server-Sent Events) about new moves.
type hub struct {
	mu   sync.Mutex
	subs map[string]map[chan int]struct{}
}

func (h *hub) subscribe(game string) chan int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[string]map[chan int]struct{}{}
	}
	if h.subs[game] == nil {
		h.subs[game] = map[chan int]struct{}{}
	}
	ch := make(chan int, 1)
	h.subs[game][ch] = struct{}{}
	return ch
}

func (h *hub) unsubscribe(game string, ch chan int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs[game], ch)
	if len(h.subs[game]) == 0 {
		delete(h.subs, game)
	}
}

func (h *hub) publish(game string, version int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs[game] {
		select {
		case ch <- version:
		default: // a pending notification is enough
		}
	}
}

func (s *Server) schiffeRoutes(mux *http.ServeMux) {
	m := func(h func(http.ResponseWriter, *http.Request, account.Account)) http.Handler {
		return s.Module(account.Schiffe, h)
	}
	mux.Handle("GET /schiffe", m(s.schiffeList))
	mux.Handle("POST /schiffe", m(s.schiffeChallenge))
	mux.Handle("GET /schiffe/{id}", m(s.schiffeGame))
	mux.Handle("POST /schiffe/{id}/aufstellung", m(s.schiffePlace))
	mux.Handle("POST /schiffe/{id}/schuss", m(s.schiffeFire))
	mux.Handle("GET /schiffe/{id}/ereignisse", m(s.schiffeEvents))
}

type gameRow struct {
	schiffe.Game
	Opponent string
	MyTurn   bool
	Won      bool
	Variant  string
}

type schiffeList struct {
	Games     []gameRow
	Opponents []account.Account
	Variants  []schiffe.VariantInfo
}

func variantName(v schiffe.Variant) string {
	for _, i := range schiffe.Variants {
		if i.ID == v {
			return i.Name
		}
	}
	return string(v)
}

func (s *Server) schiffeList(w http.ResponseWriter, r *http.Request, a account.Account) {
	s.renderSchiffeList(w, r, a, http.StatusOK, "")
}

func (s *Server) renderSchiffeList(w http.ResponseWriter, r *http.Request, a account.Account, status int, errMsg string) {
	games, err := s.Schiffe.Games(r.Context(), a)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names, all, err := s.names(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := schiffeList{Variants: schiffe.Variants}
	for _, g := range games {
		d.Games = append(d.Games, gameRow{Game: g, Opponent: names[g.Opponent(a.ID)], MyTurn: g.Turn == a.ID, Won: g.Winner == a.ID, Variant: variantName(g.Variant)})
	}
	for _, c := range all {
		if c.ID != a.ID && c.Status == account.Active && c.Can(account.Schiffe) {
			d.Opponents = append(d.Opponents, c)
		}
	}
	s.render(w, r, status, "schiffe/list", Page{Title: "Schiffe versenken", Module: account.Schiffe, Error: errMsg, Data: d})
}

func (s *Server) schiffeChallenge(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, err := s.Schiffe.Challenge(r.Context(), a, r.PostFormValue("gegner"), schiffe.Variant(r.PostFormValue("variante")),
		r.PostFormValue("beruehren") == "1", r.PostFormValue("wasser") == "1")
	if errors.Is(err, schiffe.ErrState) {
		s.renderSchiffeList(w, r, a, http.StatusUnprocessableEntity, "Das Spiel konnte nicht angelegt werden: "+err.Error()+".")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.hub.publish(g.ID, g.Version)
	s.redirect(w, r, pathGame+g.ID, "Spiel angelegt. Stell deine Flotte auf.")
}

// ── board view ────────────────────────────────────────

type cell struct {
	X, Y  int
	Coord string
	Class string // empty, ship, mine, hit, sunk, miss, boom, blocked
	Label string
	Open  bool // may be shot now
}

type boardRow struct {
	Label string
	Cells []cell
}

type board struct {
	Cols []string
	Rows []boardRow
}

type gameView struct {
	Game      schiffe.Game
	Me        string
	Opponent  string
	Variant   schiffe.VariantInfo
	MyTurn    bool
	Placed    bool
	Shots     int // shots per turn
	Salvo     bool
	Own       board
	Target    board
	LastShots []string
	Won       bool
	// Mines variant: the ships that may fire.
	Mines   bool
	Gunners []gunner
	// setup form
	Proposal      []shipField
	ProposalMines []string
	Size          int
}

// gunner is a ship that may fire in the Mines variant.
type gunner struct {
	Index   int
	Label   string
	Checked bool
}

type shipField struct {
	Name, Start string
	Size        int
	Horizontal  bool
}

func makeBoard(g schiffe.Game, owner string, showShips, shootable bool) board {
	n := g.Variant.Size()
	b := board{}
	for x := range n {
		b.Cols = append(b.Cols, string(rune('A'+x)))
	}
	st := boardStateOf(g, owner, showShips)
	for y := range n {
		row := boardRow{Label: strconv.Itoa(y + 1)}
		for x := range n {
			row.Cells = append(row.Cells, st.cell(x, y, shootable))
		}
		b.Rows = append(b.Rows, row)
	}
	return b
}

// boardState is what a board shows per cell.
type boardState struct {
	shots         map[[2]int]schiffe.Result
	sunk, blocked map[[2]int]bool
	ships, mines  map[[2]int]bool // only with the fleet shown
}

func boardStateOf(g schiffe.Game, owner string, showShips bool) boardState {
	st := boardState{shots: map[[2]int]schiffe.Result{}, sunk: cellSet(g.SunkShips(owner)), blocked: g.Blocked(owner),
		ships: map[[2]int]bool{}, mines: map[[2]int]bool{}}
	for _, sh := range g.ShotsAt(owner) {
		st.shots[[2]int{sh.X, sh.Y}] = sh.Result
	}
	if showShips {
		st.ships = cellSet(g.FleetOf(owner))
		for _, m := range g.MinesOf(owner) {
			st.mines[m] = true
		}
	}
	return st
}

// cellSet are the cells of the ships.
func cellSet(ships []schiffe.Ship) map[[2]int]bool {
	m := map[[2]int]bool{}
	for _, sh := range ships {
		for _, c := range sh.Cells() {
			m[c] = true
		}
	}
	return m
}

func (st boardState) cell(x, y int, shootable bool) cell {
	c := [2]int{x, y}
	k := cell{X: x, Y: y, Coord: schiffe.Coord(x, y), Class: "empty", Label: "offen"}
	res, shot := st.shots[c]
	switch {
	case st.sunk[c]:
		k.Class, k.Label = "sunk", "versenkt"
	case shot && res == schiffe.Mine:
		k.Class, k.Label = "boom", "Seemine explodiert"
	case shot && res != schiffe.Miss:
		k.Class, k.Label = "hit", "Treffer"
	case shot:
		k.Class, k.Label = "miss", "Wasser"
	case st.blocked[c]:
		k.Class, k.Label = "blocked", "Wasser (neben versenktem Schiff)"
	case st.ships[c]:
		k.Class, k.Label = "ship", "Schiff"
	case st.mines[c]:
		k.Class, k.Label = "mine", "Seemine"
	default:
		k.Open = shootable
	}
	return k
}

func (s *Server) schiffeGame(w http.ResponseWriter, r *http.Request, a account.Account) {
	g, err := s.Schiffe.Load(r.Context(), a, r.PathValue("id"))
	if errors.Is(err, schiffe.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.renderGame(w, r, a, g, http.StatusOK, "", nil)
}

// setup is a fleet with mines as entered or proposed for the setup form.
type setup struct {
	Ships []schiffe.Ship
	Mines [][2]int
}

func (s *Server) renderGame(w http.ResponseWriter, r *http.Request, a account.Account, g schiffe.Game, status int, errMsg string, proposal *setup) {
	names, _, err := s.names(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	opp := g.Opponent(a.ID)
	v := gameView{Game: g, Me: a.ID, Opponent: names[opp], MyTurn: g.Status == schiffe.Playing && g.Turn == a.ID,
		Placed: g.FleetOf(a.ID) != nil, Salvo: g.Variant == schiffe.Salvo, Won: g.Winner == a.ID, Size: g.Variant.Size(),
		Mines: g.Variant.Mines() > 0}
	for _, i := range schiffe.Variants {
		if i.ID == g.Variant {
			v.Variant = i
		}
	}
	if g.Status == schiffe.Setup && !v.Placed {
		v.showSetup(g, a.ID, proposal)
	} else {
		v.showPlay(g, a.ID, opp, names)
	}
	p := Page{Title: "Schiffe versenken", Module: account.Schiffe, Error: errMsg, Data: v,
		Scripts: []Script{{Src: "/static/schiffe.js", Module: true}}}
	s.render(w, r, status, "schiffe/game", p)
}

// showSetup shows the setup form with proposal, or a new one.
func (v *gameView) showSetup(g schiffe.Game, me string, proposal *setup) {
	if proposal == nil {
		ships, mines := schiffe.Proposal(g.Variant, g.Touching)
		proposal = &setup{ships, mines}
	}
	for _, sh := range proposal.Ships {
		v.Proposal = append(v.Proposal, shipField{Name: schiffe.ShipNames[sh.Size], Start: schiffe.Coord(sh.X, sh.Y), Size: sh.Size, Horizontal: sh.Horizontal})
	}
	for _, m := range proposal.Mines {
		v.ProposalMines = append(v.ProposalMines, schiffe.Coord(m[0], m[1]))
	}
	v.Own = makeBoard(schiffe.Game{Variant: g.Variant, PlayerA: me, FleetA: proposal.Ships, MinesA: proposal.Mines}, me, true, false)
}

// showPlay shows both boards and the last five shots.
func (v *gameView) showPlay(g schiffe.Game, me, opp string, names map[string]string) {
	v.Shots = g.ShotsPerTurn(me)
	if v.Mines && v.MyTurn {
		v.Gunners = gunners(g, me)
	}
	v.Own = makeBoard(g, me, true, false)
	// After the game both fleets are revealed.
	v.Target = makeBoard(g, opp, g.Status == schiffe.Finished, v.MyTurn)
	for i := len(g.Shots) - 1; i >= 0 && len(v.LastShots) < 5; i-- {
		sh := g.Shots[i]
		who := "Du"
		if sh.Shooter != me {
			who = names[sh.Shooter]
		}
		v.LastShots = append(v.LastShots, fmt.Sprintf("%s: %s – %s", who, schiffe.Coord(sh.X, sh.Y), shotText(g, sh)))
	}
}

// shotText describes a shot's result; a mine names the ship it sank.
func shotText(g schiffe.Game, sh schiffe.Shot) string {
	switch sh.Result {
	case schiffe.Miss:
		return "Wasser"
	case schiffe.Hit:
		return "Treffer"
	case schiffe.Sunk:
		return "Treffer versenkt"
	case schiffe.Mine:
		fleet := g.FleetOf(sh.Shooter)
		if sh.Ship >= 0 && sh.Ship < len(fleet) {
			return "Seemine! " + schiffe.ShipNames[fleet[sh.Ship].Size] + " gesunken"
		}
		return "Seemine!"
	}
	return string(sh.Result)
}

// gunners lists p's ships afloat. Preselected is the ship p fired with last,
// if it still floats, else the smallest one: a mine then costs the least.
func gunners(g schiffe.Game, p string) []gunner {
	last := schiffe.NoShip
	for _, sh := range g.Shots {
		if sh.Shooter == p {
			last = sh.Ship
		}
	}
	fleet := g.FleetOf(p)
	var out []gunner
	pick := -1
	for i, sh := range fleet {
		if !g.Afloat(p, i) {
			continue
		}
		out = append(out, gunner{Index: i, Label: fmt.Sprintf("%s (%s)", schiffe.ShipNames[sh.Size], schiffe.Coord(sh.X, sh.Y))})
		if pick < 0 || sh.Size <= fleet[out[pick].Index].Size {
			pick = len(out) - 1
		}
	}
	for j, o := range out {
		if o.Index == last {
			pick = j
		}
	}
	if pick >= 0 {
		out[pick].Checked = true
	}
	return out
}

func (s *Server) schiffeGameErr(w http.ResponseWriter, r *http.Request, a account.Account, gameID string, err error, proposal *setup) {
	g, lerr := s.Schiffe.Load(r.Context(), a, gameID)
	if errors.Is(lerr, schiffe.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if lerr != nil {
		s.fail(w, r, lerr)
		return
	}
	switch {
	case errors.Is(err, schiffe.ErrPlacement), errors.Is(err, schiffe.ErrShot), errors.Is(err, schiffe.ErrNotTurn), errors.Is(err, schiffe.ErrState):
		s.renderGame(w, r, a, g, http.StatusUnprocessableEntity, err.Error()+".", proposal)
	case errors.Is(err, schiffe.ErrConflict):
		s.renderGame(w, r, a, g, http.StatusConflict, "Das Spiel hat sich gerade geändert – schau dir den neuen Stand an.", nil)
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) schiffePlace(w http.ResponseWriter, r *http.Request, a account.Account) {
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	g, err := s.Schiffe.Load(r.Context(), a, id)
	if errors.Is(err, schiffe.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ships, err := schiffe.ParseFleet(r.PostForm["start[]"], r.PostForm["richtung[]"], g.Variant.Size())
	var mines [][2]int
	if err == nil {
		mines, err = schiffe.ParseMines(r.PostForm["mine[]"], g.Variant.Mines(), g.Variant.Size())
	}
	if err == nil {
		g, err = s.Schiffe.Place(r.Context(), a, id, ships, mines)
	}
	if err != nil {
		var keep *setup
		if ships != nil && len(mines) == g.Variant.Mines() {
			keep = &setup{ships, mines} // show what was entered, with the error
		}
		s.schiffeGameErr(w, r, a, id, err, keep)
		return
	}
	s.hub.publish(id, g.Version)
	s.redirect(w, r, pathGame+id, "Flotte aufgestellt.")
}

// shotForm reads the cells shot at ("c") and the firing ship ("schiff",
// mines variant only; NoShip without it).
func shotForm(r *http.Request, size int) ([][2]int, int, error) {
	var cells [][2]int
	for _, c := range r.PostForm["c"] {
		x, y, err := schiffe.ParseCoord(c, size)
		if err != nil {
			return nil, 0, fmt.Errorf("%w: %v", schiffe.ErrShot, err)
		}
		cells = append(cells, [2]int{x, y})
	}
	v, ok := r.PostForm["schiff"]
	if !ok {
		return cells, schiffe.NoShip, nil
	}
	n, err := strconv.Atoi(v[0])
	if err != nil || len(v) != 1 {
		return nil, 0, fmt.Errorf("%w: unbekanntes Schiff", schiffe.ErrShot)
	}
	return cells, n, nil
}

func (s *Server) schiffeFire(w http.ResponseWriter, r *http.Request, a account.Account) {
	id := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		s.status(w, r, http.StatusBadRequest)
		return
	}
	g, err := s.Schiffe.Load(r.Context(), a, id)
	if errors.Is(err, schiffe.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cells, ship, err := shotForm(r, g.Variant.Size())
	var shots []schiffe.Shot
	if err == nil {
		g, shots, err = s.Schiffe.Fire(r.Context(), a, id, cells, ship)
	}
	if err != nil {
		s.schiffeGameErr(w, r, a, id, err, nil)
		return
	}
	s.hub.publish(id, g.Version)
	var said []string
	for _, sh := range shots {
		said = append(said, schiffe.Coord(sh.X, sh.Y)+": "+shotText(g, sh))
	}
	msg := strings.Join(said, ", ")
	switch {
	case g.Status == schiffe.Finished && g.Winner == a.ID:
		msg += " – gewonnen!"
	case g.Status == schiffe.Finished:
		msg += " – das war dein letztes Schiff, verloren."
	}
	s.redirect(w, r, pathGame+id, msg)
}

// schiffeEvents streams "update" events with the new game version.
func (s *Server) schiffeEvents(w http.ResponseWriter, r *http.Request, a account.Account) {
	id := r.PathValue("id")
	g, err := s.Schiffe.Load(r.Context(), a, id)
	if errors.Is(err, schiffe.ErrNotFound) {
		s.status(w, r, http.StatusNotFound)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		s.fail(w, r, errors.New("schiffe: response writer cannot flush"))
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // DSM reverse proxy (nginx): do not buffer
	ch := s.hub.subscribe(id)
	defer s.hub.unsubscribe(id, ch)
	_, _ = fmt.Fprintf(w, "retry: 3000\nevent: update\ndata: %d\n\n", g.Version)
	fl.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case v := <-ch:
			if _, err := fmt.Fprintf(w, "event: update\ndata: %d\n\n", v); err != nil {
				slog.Warn("sse write", "err", err)
				return
			}
			fl.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}
