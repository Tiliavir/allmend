package finanzen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Quotes provides prices and fund profiles (Alpha Vantage).
type Quotes interface {
	Daily(ctx context.Context, symbol string) ([]Price, error) // recent closes, ascending
	Profile(ctx context.Context, symbol, kind string) ([]Weight, error)
}

// DailySource provides daily closes from a start date on (EODHD, for SIX
// titles; ADR six-prices-eodhd).
type DailySource interface {
	DailySince(ctx context.Context, symbol, from string) ([]Price, error) // ascending
}

// SIXSuffix marks symbols of the SIX Swiss Exchange. Their prices come from
// the SIX source, not from Quotes.
const SIXSuffix = ".SW"

// IsSIX reports whether symbol is a SIX title.
func IsSIX(symbol string) bool { return strings.HasSuffix(symbol, SIXSuffix) }

// Rates provides exchange rates (Frankfurter).
type Rates interface {
	Latest(ctx context.Context, currency, base string) (Rate, error)
}

// Refresher loads market data into the Market store. It is run once a day
// and on demand by an admin.
type Refresher struct {
	Market     Market
	Quotes     Quotes      // nil: no API key, prices are not fetched
	SIX        DailySource // nil: no EODHD key, SIX prices are not fetched
	Rates      Rates
	Base       string
	Now        func() time.Time
	Pause      time.Duration // between calls to one provider (rate limit)
	Budget     int           // Quotes calls per run (free tier: 25 a day)
	SIXBudget  int           // SIX calls per run (free tier: 20 a day)
	ProfileAge time.Duration // refresh profiles older than this

	mu sync.Mutex // one run at a time
}

// Start runs a refresh in the background; false if one is running.
func (r *Refresher) Start(ctx context.Context) bool {
	if !r.mu.TryLock() {
		return false
	}
	go func() {
		defer r.mu.Unlock()
		r.Run(context.WithoutCancel(ctx))
	}()
	return true
}

// limiter counts the calls to one provider and pauses between them.
type limiter struct {
	calls, budget int
	pause         time.Duration
}

// take reports whether one more call may be made, after the pause.
func (l *limiter) take(ctx context.Context) bool {
	if l.calls >= l.budget {
		return false
	}
	if l.calls > 0 && l.pause > 0 {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(l.pause):
		}
	}
	l.calls++
	return true
}

func orDefault(n, d int) int {
	if n <= 0 {
		return d
	}
	return n
}

func (r *Refresher) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

// Run fetches what is missing and records the outcome. Stored prices are
// never overwritten; a failed symbol keeps its old data.
func (r *Refresher) Run(ctx context.Context) Run {
	x := &refresh{r: r, av: &limiter{budget: orDefault(r.Budget, 25), pause: r.Pause}, six: &limiter{budget: orDefault(r.SIXBudget, 20), pause: r.Pause}}
	curs := x.rates(ctx)
	avSyms, sixSyms := x.symbols(ctx)
	x.avPrices(ctx, avSyms)
	x.sixPrices(ctx, sixSyms)
	x.profiles(ctx, avSyms)
	run := Run{At: r.now(), OK: len(x.errs) == 0}
	msg := fmt.Sprintf("%d neue Kurse, %d von %d Wechselkursen", x.newPrices, x.newRates, len(curs))
	if len(x.notes) > 0 {
		msg += ", " + strings.Join(x.notes, ", ")
	}
	if len(x.errs) > 0 {
		msg += ". Fehler: " + strings.Join(x.errs, "; ")
	}
	run.Message = msg
	if err := r.Market.AddRun(context.WithoutCancel(ctx), run); err != nil {
		slog.Error("finanzen: store run", "err", err)
	}
	if run.OK {
		slog.Info("finanzen: market data refreshed", "prices", x.newPrices, "calls", x.av.calls, "six_calls", x.six.calls)
	} else {
		slog.Warn("finanzen: market data refresh had errors", "detail", msg)
	}
	return run
}

// refresh is the state of one Run: its budgets, counts and messages.
type refresh struct {
	r                   *Refresher
	av, six             *limiter
	errs, notes         []string
	newPrices, newRates int
}

func (x *refresh) fail(what string, err error) { x.errs = append(x.errs, what+": "+err.Error()) }

// rates stores today's rate of every currency in use; it returns them.
func (x *refresh) rates(ctx context.Context) []string {
	curs, err := x.r.Market.Currencies(ctx, x.r.Base)
	if err != nil {
		x.fail("Währungen", err)
	}
	for _, c := range curs {
		rate, err := x.r.Rates.Latest(ctx, c, x.r.Base)
		if err == nil {
			err = x.r.Market.AddRate(ctx, rate, x.r.now())
		}
		if err != nil {
			x.fail(c, err)
			continue
		}
		x.newRates++
	}
	return curs
}

// symbols splits the symbols in use by source; a source without key or
// budget is reported.
func (x *refresh) symbols(ctx context.Context) (avSyms, sixSyms []SymbolUse) {
	syms, err := x.r.Market.Symbols(ctx)
	if err != nil {
		x.fail("Wertpapiere", err)
	}
	for _, s := range syms {
		if IsSIX(s.Symbol) {
			sixSyms = append(sixSyms, s)
		} else {
			avSyms = append(avSyms, s)
		}
	}
	if x.r.Quotes == nil && len(avSyms) > 0 {
		x.errs = append(x.errs, "Kein Alpha-Vantage-Schlüssel (ALLMEND_ALPHAVANTAGE_KEY), Kurse werden nicht geladen")
		avSyms = nil
	}
	if x.r.SIX == nil && len(sixSyms) > 0 {
		x.errs = append(x.errs, fmt.Sprintf("Kein EODHD-Schlüssel (ALLMEND_EODHD_KEY), Kurse der %d SIX-Titel (%s) werden nicht geladen", len(sixSyms), SIXSuffix))
		sixSyms = nil
	}
	if len(avSyms) > x.av.budget {
		x.errs = append(x.errs, fmt.Sprintf("%d Kurssymbole, aber nur %d Abfragen pro Tag möglich", len(avSyms), x.av.budget))
	}
	if len(sixSyms) > x.six.budget {
		x.errs = append(x.errs, fmt.Sprintf("%d SIX-Kurssymbole, aber nur %d EODHD-Abfragen pro Tag möglich", len(sixSyms), x.six.budget))
	}
	return avSyms, sixSyms
}

// store keeps the new prices of symbol.
func (x *refresh) store(ctx context.Context, symbol string, ps []Price, err error) {
	if err == nil {
		var n int
		n, err = x.r.Market.AddPrices(ctx, symbol, ps, x.r.now())
		x.newPrices += n
	}
	if err != nil {
		x.fail(symbol, err)
	}
}

func (x *refresh) avPrices(ctx context.Context, syms []SymbolUse) {
	for _, s := range syms {
		if !x.av.take(ctx) {
			return
		}
		ps, err := x.r.Quotes.Daily(ctx, s.Symbol)
		x.store(ctx, s.Symbol, ps, err)
	}
}

// sixPrices loads SIX prices from the last stored close on; a new symbol
// gets the year of history the free plan offers.
func (x *refresh) sixPrices(ctx context.Context, syms []SymbolUse) {
	for _, s := range syms {
		have, err := x.r.Market.Prices(ctx, s.Symbol)
		if err != nil {
			x.fail(s.Symbol, err)
			continue
		}
		from := x.r.now().AddDate(-1, 0, 0).Format(time.DateOnly)
		if len(have) > 0 {
			from = have[len(have)-1].Date
		}
		if !x.six.take(ctx) {
			return
		}
		ps, err := x.r.SIX.DailySince(ctx, s.Symbol, from)
		x.store(ctx, s.Symbol, ps, err)
	}
}

// profiles refreshes the oldest profiles with what is left of the budget.
// Profiles change slowly. Only ETFs and funds from Alpha Vantage: a stock is
// its own composition and its overview is a paid endpoint; EODHD gives no
// composition.
func (x *refresh) profiles(ctx context.Context, syms []SymbolUse) {
	for _, s := range syms {
		if x.av.calls >= x.av.budget {
			return
		}
		if s.Kind == Stock || !x.profileDue(ctx, s.Symbol) {
			continue
		}
		if !x.av.take(ctx) {
			return
		}
		ws, err := x.r.Quotes.Profile(ctx, s.Symbol, s.Kind)
		if err == nil {
			err = x.r.Market.SetProfile(ctx, Profile{Symbol: s.Symbol, FetchedAt: x.r.now(), Weights: ws})
		}
		if err != nil {
			x.fail(s.Symbol+" (Zusammensetzung)", err)
		} else {
			x.notes = append(x.notes, "Zusammensetzung "+s.Symbol)
		}
	}
}

// profileDue reports whether symbol has no profile or an old one; a failed
// lookup is reported and skips the symbol.
func (x *refresh) profileDue(ctx context.Context, symbol string) bool {
	p, err := x.r.Market.Profile(ctx, symbol)
	switch {
	case err == nil:
		return x.r.now().Sub(p.FetchedAt) >= x.r.ProfileAge
	case errors.Is(err, ErrNotFound):
		return true
	default:
		x.fail(symbol, err)
		return false
	}
}

// Schedule runs r every day at hour:00 in loc until ctx ends.
func (r *Refresher) Schedule(ctx context.Context, loc *time.Location, hour int) {
	for {
		now := time.Now().In(loc)
		next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, loc)
		if !next.After(now) {
			next = time.Date(now.Year(), now.Month(), now.Day()+1, hour, 0, 0, 0, loc)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
			r.mu.Lock()
			r.Run(ctx)
			r.mu.Unlock()
		}
	}
}
