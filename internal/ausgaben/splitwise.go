package ausgaben

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Splitwise export ("Export as spreadsheet"), one group:
//
//	Date,Description,Category,Cost,Currency,<Person A>,<Person B>,…
//	(blank line)
//	2025-01-03,Wochenmarkt,Groceries,30.00,EUR,15.00,-15.00
//	…
//	(blank line)
//	2025-02-01,Total balance, , ,EUR,15.00,-15.00
//
// A person's column is their net effect: what they paid minus their share.
// Category "Payment" marks a payment between two people. Rows where every
// net is zero had no effect on anyone (Splitwise does not export who paid).
// Other categories are mapped to the fixed list (FromSplitwise); an unknown
// one is an error.

const maxImportRows = 100_000

var (
	swAmountRe = regexp.MustCompile(`^\d{1,10}\.\d{2}$`)
	swNetRe    = regexp.MustCompile(`^-?\d{1,10}\.\d{2}$`)
)

func swCents(s string, re *regexp.Regexp) (int64, bool) {
	if !re.MatchString(s) {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	whole, frac, _ := strings.Cut(strings.TrimPrefix(s, "-"), ".")
	w, err1 := strconv.ParseInt(whole, 10, 64)
	f, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil {
		return 0, false
	}
	c := w*100 + f
	if neg {
		c = -c
	}
	return c, true
}

// ParseSplitwise reads a Splitwise group export into entries of g (without
// ID, version and timestamps). names maps each person column of the file to a
// member of g; every column must be mapped and every member must have a
// column. The "Total balance" rows must match the computed balances. Any
// unexpected row aborts the whole import with all problems listed by line.
func ParseSplitwise(r io.Reader, g Group, names map[string]string) ([]Entry, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return nil, (&Problems{"Datei ist leer oder kein CSV"}).Err()
	}
	if len(header) > 0 {
		header[0] = strings.TrimPrefix(header[0], "\ufeff")
	}
	if len(header) < len(swFixed)+MinMembers || !slices.Equal(header[:len(swFixed)], swFixed) {
		return nil, (&Problems{"Kopfzeile passt nicht zu einem Splitwise-Export (Date,Description,Category,Cost,Currency,Personen…)"}).Err()
	}
	im := &swImport{g: g, fields: len(header), cols: header[len(swFixed):], computed: map[string][]int64{}, totals: map[string][]int64{}}
	if im.mapColumns(names); len(im.p) > 0 {
		return nil, im.p.Err()
	}
	if err := im.readRows(cr); err != nil {
		return nil, err
	}
	if len(im.p) > 0 {
		return nil, im.p.Err() // balances would only repeat the row problems
	}
	im.checkBalances()
	if len(im.out) == 0 && len(im.p) == 0 {
		im.p.add(true, "Keine Buchungen in der Datei")
	}
	if len(im.p) > 0 {
		return nil, im.p.Err()
	}
	return im.out, nil
}

// swFixed are the columns of a Splitwise export before the person columns.
var swFixed = []string{"Date", "Description", "Category", "Cost", "Currency"}

// swImport is the state of one Splitwise import.
type swImport struct {
	g        Group
	fields   int      // per row
	cols     []string // person columns
	ids      []string // member per person column
	computed map[string][]int64
	totals   map[string][]int64 // the "Total balance" rows per currency
	out      []Entry
	p        Problems
}

// mapColumns maps every person column to a member; every member needs one.
func (im *swImport) mapColumns(names map[string]string) {
	im.ids = make([]string, len(im.cols))
	for i, c := range im.cols {
		id, ok := names[c]
		switch {
		case !ok:
			im.p.add(true, fmt.Sprintf("Spalte „%s“ ist niemandem zugeordnet", c))
		case !im.g.IsMember(id):
			im.p.add(true, fmt.Sprintf("Spalte „%s“ ist niemandem aus der Gruppe zugeordnet", c))
		case slices.Contains(im.ids, id):
			im.p.add(true, fmt.Sprintf("Spalte „%s“: diese Person hat schon eine Spalte", c))
		}
		im.ids[i] = id
	}
	for _, m := range im.g.Members {
		im.p.add(!slices.Contains(im.ids, m), "Eine Person der Gruppe hat keine Spalte in der Datei")
	}
}

// readRows reads the rows after the header; row problems are collected,
// an unreadable file is an error.
func (im *swImport) readRows(cr *csv.Reader) error {
	for {
		rec, err := cr.Read() // skips the blank lines between Splitwise's blocks
		if errors.Is(err, io.EOF) {
			return nil
		}
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			return (&Problems{fmt.Sprintf("Zeile %d: kein gültiges CSV", pe.Line)}).Err()
		}
		if err != nil {
			return err
		}
		if len(im.out) >= maxImportRows {
			return (&Problems{"Zu viele Zeilen"}).Err()
		}
		if msg := im.row(rec); msg != "" {
			line, _ := cr.FieldPos(0)
			im.p.add(true, fmt.Sprintf("Zeile %d: %s", line, msg))
		}
	}
}

// row takes one booking or "Total balance" row; the result says what is wrong.
func (im *swImport) row(rec []string) string {
	if len(rec) != im.fields {
		return fmt.Sprintf("%d statt %d Felder", len(rec), im.fields)
	}
	cur := rec[4]
	if !ValidCurrency(cur) {
		return fmt.Sprintf("Währung „%s“ ungültig", cur)
	}
	nets := make([]int64, len(im.ids))
	for i, s := range rec[len(swFixed):] {
		n, ok := swCents(s, swNetRe)
		if !ok {
			return fmt.Sprintf("Betrag „%s“ in Spalte „%s“ ungültig", s, im.cols[i])
		}
		nets[i] = n
	}
	if rec[1] == "Total balance" {
		_, dup := im.totals[cur]
		im.totals[cur] = nets
		if dup {
			return "Saldo für " + cur + " doppelt"
		}
		return ""
	}
	if len(im.totals) > 0 {
		return "Buchung nach dem Saldo"
	}
	e, msg := swEntry(im.g, rec, im.ids, nets)
	if msg != "" {
		return msg
	}
	if im.computed[cur] == nil {
		im.computed[cur] = make([]int64, len(im.ids))
	}
	for i, n := range nets {
		im.computed[cur][i] += n
	}
	im.out = append(im.out, e)
	return ""
}

// checkBalances compares the "Total balance" rows with the bookings.
func (im *swImport) checkBalances() {
	if len(im.totals) == 0 {
		im.p.add(true, "Die Saldo-Zeilen („Total balance“) fehlen – ist die Datei vollständig?")
		return
	}
	curs := map[string]bool{}
	for c := range im.computed {
		curs[c] = true
	}
	for c := range im.totals {
		curs[c] = true
	}
	for c := range curs {
		want, have := im.totals[c], im.computed[c]
		if want == nil {
			want = make([]int64, len(im.ids))
		}
		if have == nil {
			have = make([]int64, len(im.ids))
		}
		im.p.add(!slices.Equal(want, have), "Saldo in "+c+" stimmt nicht mit den Buchungen überein – ist die Datei vollständig?")
	}
}

// swEntry converts one booking row; msg says what is wrong.
func swEntry(g Group, rec, ids []string, nets []int64) (Entry, string) {
	e := Entry{GroupID: g.ID, Date: rec[0], Description: strings.TrimSpace(rec[1]), Category: strings.TrimSpace(rec[2]), Currency: rec[4], Kind: Expense}
	if !ValidDate(e.Date) {
		return e, fmt.Sprintf("Datum „%s“ ungültig", rec[0])
	}
	cost, ok := swCents(rec[3], swAmountRe)
	if !ok || cost == 0 {
		return e, fmt.Sprintf("Betrag „%s“ ungültig", rec[3])
	}
	e.Amount = cost
	if e.Description == "" {
		return e, "Beschreibung fehlt"
	}
	payer, receivers, msg := swPayer(nets)
	if msg != "" {
		return e, msg
	}
	if e.Category == "Payment" {
		return swPayment(e, ids, nets, payer, receivers)
	}
	sub, ok := FromSplitwise(e.Category)
	if !ok {
		return e, fmt.Sprintf("Kategorie „%s“ unbekannt", e.Category)
	}
	e.Category = sub.Key
	if payer < 0 {
		return e, "" // nobody affected: nicht geteilt
	}
	e.PaidBy = ids[payer]
	if cost-nets[payer] < 0 {
		return e, "Anteil der zahlenden Person wäre negativ"
	}
	e.Shares = swShares(g, ids, nets, payer, cost)
	return e, ""
}

// swPayer finds the one person who paid (net > 0; -1 if nobody) and counts
// those who owe; msg says what is wrong.
func swPayer(nets []int64) (payer, receivers int, msg string) {
	var sum int64
	payer = -1
	for i, n := range nets {
		sum += n
		if n > 0 && payer >= 0 {
			return payer, receivers, "mehrere Personen haben bezahlt – das wird nicht unterstützt"
		}
		if n > 0 {
			payer = i
		}
		if n < 0 {
			receivers++
		}
	}
	if sum != 0 {
		return payer, receivers, "die Personen-Spalten ergeben nicht null"
	}
	return payer, receivers, ""
}

// swPayment converts a "Payment" row: one person pays another the cost.
func swPayment(e Entry, ids []string, nets []int64, payer, receivers int) (Entry, string) {
	if payer < 0 || receivers != 1 || nets[payer] != e.Amount {
		return e, "Zahlung passt nicht zum Betrag"
	}
	e.Kind, e.Category, e.PaidBy = Payment, "", ids[payer]
	for i, n := range nets {
		if n < 0 {
			e.Shares = []Share{{ids[i], e.Amount}}
		}
	}
	return e, ""
}

// swShares are the members' shares of an expense of cost paid by payer.
func swShares(g Group, ids []string, nets []int64, payer int, cost int64) []Share {
	var shares []Share
	for _, m := range g.Members {
		i := slices.Index(ids, m)
		owed := -nets[i]
		if i == payer {
			owed = cost - nets[i]
		}
		if owed > 0 {
			shares = append(shares, Share{m, owed})
		}
	}
	return shares
}
