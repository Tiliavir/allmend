package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/tiliavir/allmend/internal/ausgaben"
)

// Every write of an entry or a recurring expense records its new version
// first (expense_changes, expense_recurring_changes); triggers refuse a
// write without it (migration v16).

// recordEntry stores version e.Version of e as written by by ("" = booked).
func recordEntry(ctx context.Context, tx *sql.Tx, e ausgaben.Entry, action ausgaben.Action, by string, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO expense_changes (entry_id, version, group_id, action, account_id, at, kind, date, description, category, amount, currency, paid_by, recurring_id)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, e.ID, e.Version, e.GroupID, string(action), nullS(by), fmtTime(at), string(e.Kind), e.Date, e.Description, e.Category,
		e.Amount, e.Currency, nullS(e.PaidBy), nullS(e.RecurringID)); err != nil {
		return fmt.Errorf("store.Ausgaben record entry: %w", err)
	}
	for _, s := range e.Shares {
		if _, err := tx.ExecContext(ctx, `INSERT INTO expense_change_shares (entry_id, version, group_id, account_id, amount) VALUES (?,?,?,?,?)`,
			e.ID, e.Version, e.GroupID, s.AccountID, s.Amount); err != nil {
			return fmt.Errorf("store.Ausgaben record entry share: %w", err)
		}
	}
	return nil
}

// recordRecurring stores version x.Version of x as written by by ("" = booked).
func recordRecurring(ctx context.Context, tx *sql.Tx, x ausgaben.Recurring, action ausgaben.Action, by string, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO expense_recurring_changes (recurring_id, version, group_id, action, account_id, at, description, category, amount, currency, paid_by, day, next_date)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.Version, x.GroupID, string(action), nullS(by), fmtTime(at), x.Description, x.Category,
		x.Amount, x.Currency, x.PaidBy, x.Day, x.Next); err != nil {
		return fmt.Errorf("store.Ausgaben record recurring: %w", err)
	}
	for _, s := range x.Shares {
		if _, err := tx.ExecContext(ctx, `INSERT INTO expense_recurring_change_shares (recurring_id, version, group_id, account_id, amount) VALUES (?,?,?,?,?)`,
			x.ID, x.Version, x.GroupID, s.AccountID, s.Amount); err != nil {
			return fmt.Errorf("store.Ausgaben record recurring share: %w", err)
		}
	}
	return nil
}

// expect checks that a row of table (entries: not deleted) is at version
// want: ErrNotFound or ErrConflict otherwise. It runs before a version is
// recorded, so a stale write reports a conflict, not a duplicate version.
func expect(ctx context.Context, tx *sql.Tx, table, groupID, id string, want int) error {
	q := `SELECT version FROM expense_recurring WHERE id = ? AND group_id = ?`
	if table == "expense_entries" {
		q = `SELECT version FROM expense_entries WHERE id = ? AND group_id = ? AND deleted_at IS NULL`
	}
	var v int
	err := tx.QueryRowContext(ctx, q, id, groupID).Scan(&v)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return ausgaben.ErrNotFound
	case err != nil:
		return fmt.Errorf("store.Ausgaben version: %w", err)
	case v != want:
		return ausgaben.ErrConflict
	}
	return nil
}

// ── reading changes ───────────────────────────────────

// Changes lists who changed what and when in the group (every version).
func (r *Ausgaben) Changes(ctx context.Context, member, groupID string) ([]ausgaben.ChangeRef, error) {
	if err := r.member(ctx, r.s.db, member, groupID); err != nil {
		return nil, err
	}
	rows, err := r.s.db.QueryContext(ctx, `SELECT entry_id, 0, account_id, at FROM expense_changes WHERE group_id = ?
UNION ALL SELECT recurring_id, 1, account_id, at FROM expense_recurring_changes WHERE group_id = ?`, groupID, groupID)
	if err != nil {
		return nil, fmt.Errorf("store.Ausgaben.Changes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ausgaben.ChangeRef
	for rows.Next() {
		var c ausgaben.ChangeRef
		var by sql.NullString
		var at string
		if err := rows.Scan(&c.ID, &c.Recurring, &by, &at); err != nil {
			return nil, err
		}
		c.By = by.String
		if c.At, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// jsonIDs passes ids as one JSON array, read with json_each in SQL.
func jsonIDs(ids []string) (string, error) {
	b, err := json.Marshal(ids)
	return string(b), err
}

const entryVersionCols = `c.entry_id, c.version, c.group_id, c.action, c.account_id, c.at, c.kind, c.date, c.description, c.category, c.amount, c.currency, c.paid_by, c.recurring_id`

// EntryVersions lists every version of the given entries, oldest first per entry.
func (r *Ausgaben) EntryVersions(ctx context.Context, member, groupID string, ids []string) ([]ausgaben.EntryVersion, error) {
	if err := r.member(ctx, r.s.db, member, groupID); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := jsonIDs(ids)
	if err != nil {
		return nil, err
	}
	return r.entryVersions(ctx, `SELECT `+entryVersionCols+` FROM expense_changes c
WHERE c.group_id = ? AND c.entry_id IN (SELECT value FROM json_each(?)) ORDER BY c.entry_id, c.version`, groupID, list)
}

// Deleted lists the deleted entries of the group as their last version,
// latest deletion first.
func (r *Ausgaben) Deleted(ctx context.Context, member, groupID string) ([]ausgaben.EntryVersion, error) {
	if err := r.member(ctx, r.s.db, member, groupID); err != nil {
		return nil, err
	}
	vs, err := r.entryVersions(ctx, `SELECT `+entryVersionCols+` FROM expense_changes c
JOIN expense_entries e ON e.id = c.entry_id AND e.version = c.version AND e.deleted_at IS NOT NULL
WHERE c.group_id = ? ORDER BY c.entry_id`, groupID)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(vs, func(a, b ausgaben.EntryVersion) int { return b.At.Compare(a.At) })
	return vs, nil
}

func (r *Ausgaben) entryVersions(ctx context.Context, q string, args ...any) ([]ausgaben.EntryVersion, error) {
	rows, err := r.s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store.Ausgaben entry versions: %w", err)
	}
	var out []ausgaben.EntryVersion
	for rows.Next() {
		var v ausgaben.EntryVersion
		var by, paid, rec sql.NullString
		var at string
		if err := rows.Scan(&v.ID, &v.Version, &v.GroupID, &v.Action, &by, &at, &v.Kind, &v.Date, &v.Description, &v.Category, &v.Amount, &v.Currency, &paid, &rec); err != nil {
			_ = rows.Close()
			return nil, err
		}
		v.By, v.PaidBy, v.RecurringID = by.String, paid.String, rec.String
		if v.At, err = parseTime(at); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Shares, err = r.versionShares(ctx, `SELECT s.account_id, s.amount FROM expense_change_shares s
JOIN expense_members m ON m.group_id = s.group_id AND m.account_id = s.account_id
WHERE s.entry_id = ? AND s.version = ? ORDER BY m.position`, out[i].ID, out[i].Version); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Ausgaben) versionShares(ctx context.Context, q, id string, version int) ([]ausgaben.Share, error) {
	rows, err := r.s.db.QueryContext(ctx, q, id, version)
	if err != nil {
		return nil, fmt.Errorf("store.Ausgaben version shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ausgaben.Share
	for rows.Next() {
		var s ausgaben.Share
		if err := rows.Scan(&s.AccountID, &s.Amount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// RecurringVersions lists every version of the given recurring expenses,
// oldest first per recurring expense.
func (r *Ausgaben) RecurringVersions(ctx context.Context, member, groupID string, ids []string) ([]ausgaben.RecurringVersion, error) {
	if err := r.member(ctx, r.s.db, member, groupID); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := jsonIDs(ids)
	if err != nil {
		return nil, err
	}
	rows, err := r.s.db.QueryContext(ctx, `SELECT recurring_id, version, group_id, action, account_id, at, description, category, amount, currency, paid_by, day, next_date
FROM expense_recurring_changes WHERE group_id = ? AND recurring_id IN (SELECT value FROM json_each(?)) ORDER BY recurring_id, version`, groupID, list)
	if err != nil {
		return nil, fmt.Errorf("store.Ausgaben.RecurringVersions: %w", err)
	}
	var out []ausgaben.RecurringVersion
	for rows.Next() {
		var v ausgaben.RecurringVersion
		var by sql.NullString
		var at string
		if err := rows.Scan(&v.ID, &v.Version, &v.GroupID, &v.Action, &by, &at, &v.Description, &v.Category, &v.Amount, &v.Currency, &v.PaidBy, &v.Day, &v.Next); err != nil {
			_ = rows.Close()
			return nil, err
		}
		v.By = by.String
		if v.At, err = parseTime(at); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, v)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Shares, err = r.versionShares(ctx, `SELECT s.account_id, s.amount FROM expense_recurring_change_shares s
JOIN expense_members m ON m.group_id = s.group_id AND m.account_id = s.account_id
WHERE s.recurring_id = ? AND s.version = ? ORDER BY m.position`, out[i].ID, out[i].Version); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ── visits ────────────────────────────────────────────

// Visit loads member's last visit of the group.
func (r *Ausgaben) Visit(ctx context.Context, member, groupID string) (ausgaben.Visit, error) {
	var v ausgaben.Visit
	var seen, opened string
	err := r.s.db.QueryRowContext(ctx, `SELECT seen_at, opened_at FROM expense_visits WHERE group_id = ? AND account_id = ?`, groupID, member).Scan(&seen, &opened)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ausgaben.ErrNotFound // not a member (every member has a visit)
	}
	if err != nil {
		return v, fmt.Errorf("store.Ausgaben.Visit: %w", err)
	}
	if v.SeenAt, err = parseTime(seen); err == nil {
		v.OpenedAt, err = parseTime(opened)
	}
	return v, err
}

// SaveVisit stores member's visit of the group.
func (r *Ausgaben) SaveVisit(ctx context.Context, member, groupID string, v ausgaben.Visit) error {
	res, err := r.s.db.ExecContext(ctx, `UPDATE expense_visits SET seen_at = ?, opened_at = ? WHERE group_id = ? AND account_id = ?`,
		fmtTime(v.SeenAt), fmtTime(v.OpenedAt), groupID, member)
	if err != nil {
		return fmt.Errorf("store.Ausgaben.SaveVisit: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ausgaben.ErrNotFound
	}
	return nil
}

func insertVisit(ctx context.Context, tx *sql.Tx, groupID, member string, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO expense_visits (group_id, account_id, seen_at, opened_at) VALUES (?,?,?,?)`,
		groupID, member, fmtTime(at), fmtTime(at)); err != nil {
		return fmt.Errorf("store.Ausgaben visit: %w", err)
	}
	return nil
}
