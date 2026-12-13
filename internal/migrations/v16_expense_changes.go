package migrations

import (
	"context"
	"time"

	"github.com/tiliavir/allmend/internal/db"
)

// v16 keeps every version of an Ausgaben entry and recurring expense
// ("Änderung") and the last visit of each member per group
// (ADR-20261213-ausgaben-changes).
//
// The change tables are append-only: triggers refuse UPDATE and DELETE. A
// write of an entry or a recurring expense must record its new version
// first: triggers refuse an entry or recurring row whose version has no
// change row with the same values, and the removal of a recurring expense
// without a recorded "delete". So no write path can change something
// unseen.
//
// Existing rows get one "baseline" version each (their current state); old
// edits have no old values. Every member gets a visit at migration time, so
// nothing that exists now counts as new.
func v16(ctx context.Context, tx db.Tx, env db.MigrationEnv) error {
	if _, err := tx.ExecContext(ctx, v16Schema); err != nil {
		return err
	}
	now := env.Now.UTC().Format(time.RFC3339Nano)
	for _, q := range []string{
		`INSERT INTO expense_changes (entry_id, version, group_id, action, account_id, at, kind, date, description, category, amount, currency, paid_by, recurring_id)
SELECT id, version, group_id, 'baseline', COALESCE(deleted_by, updated_by), COALESCE(deleted_at, updated_at), kind, date, description, category, amount, currency, paid_by, recurring_id
FROM expense_entries`,
		`INSERT INTO expense_change_shares (entry_id, version, group_id, account_id, amount)
SELECT s.entry_id, e.version, s.group_id, s.account_id, s.amount FROM expense_shares s JOIN expense_entries e ON e.id = s.entry_id`,
		`INSERT INTO expense_recurring_changes (recurring_id, version, group_id, action, account_id, at, description, category, amount, currency, paid_by, day, next_date)
SELECT id, version, group_id, 'baseline', created_by, updated_at, description, category, amount, currency, paid_by, day, next_date FROM expense_recurring`,
		`INSERT INTO expense_recurring_change_shares (recurring_id, version, group_id, account_id, amount)
SELECT s.recurring_id, r.version, s.group_id, s.account_id, s.amount FROM expense_recurring_shares s JOIN expense_recurring r ON r.id = s.recurring_id`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO expense_visits (group_id, account_id, seen_at, opened_at) SELECT group_id, account_id, ?, ? FROM expense_members`, now, now)
	return err
}

const v16Schema = `
CREATE TABLE expense_changes (
	entry_id     TEXT    NOT NULL REFERENCES expense_entries(id) DEFERRABLE INITIALLY DEFERRED,
	version      INTEGER NOT NULL CHECK (version >= 1),
	group_id     TEXT    NOT NULL REFERENCES expense_groups(id),
	action       TEXT    NOT NULL CHECK (action IN ('baseline', 'create', 'update', 'delete', 'book')),
	account_id   TEXT    REFERENCES accounts(id),
	at           TEXT    NOT NULL,
	kind         TEXT    NOT NULL CHECK (kind IN ('ausgabe', 'zahlung')),
	date         TEXT    NOT NULL CHECK (date GLOB '[0-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9]'),
	description  TEXT    NOT NULL CHECK (length(description) <= 120),
	category     TEXT    NOT NULL,
	amount       INTEGER NOT NULL CHECK (amount > 0),
	currency     TEXT    NOT NULL CHECK (length(currency) = 3 AND currency GLOB '[A-Z][A-Z][A-Z]'),
	paid_by      TEXT,
	recurring_id TEXT,
	PRIMARY KEY (entry_id, version),
	CHECK ((account_id IS NULL) = (action = 'book')),
	CHECK (paid_by IS NOT NULL OR kind = 'ausgabe'),
	FOREIGN KEY (group_id, paid_by) REFERENCES expense_members(group_id, account_id)
) STRICT;
CREATE INDEX expense_changes_group ON expense_changes(group_id);

CREATE TABLE expense_change_shares (
	entry_id   TEXT    NOT NULL,
	version    INTEGER NOT NULL,
	group_id   TEXT    NOT NULL,
	account_id TEXT    NOT NULL,
	amount     INTEGER NOT NULL CHECK (amount >= 0),
	PRIMARY KEY (entry_id, version, account_id),
	FOREIGN KEY (entry_id, version) REFERENCES expense_changes(entry_id, version),
	FOREIGN KEY (group_id, account_id) REFERENCES expense_members(group_id, account_id)
) STRICT;

-- A recurring expense is removed when it ends, so its changes keep only its id.
CREATE TABLE expense_recurring_changes (
	recurring_id TEXT    NOT NULL,
	version      INTEGER NOT NULL CHECK (version >= 1),
	group_id     TEXT    NOT NULL REFERENCES expense_groups(id),
	action       TEXT    NOT NULL CHECK (action IN ('baseline', 'create', 'update', 'delete', 'book')),
	account_id   TEXT    REFERENCES accounts(id),
	at           TEXT    NOT NULL,
	description  TEXT    NOT NULL CHECK (length(description) BETWEEN 1 AND 120),
	category     TEXT    NOT NULL,
	amount       INTEGER NOT NULL CHECK (amount > 0),
	currency     TEXT    NOT NULL CHECK (length(currency) = 3 AND currency GLOB '[A-Z][A-Z][A-Z]'),
	paid_by      TEXT    NOT NULL,
	day          INTEGER NOT NULL CHECK (day BETWEEN 1 AND 31),
	next_date    TEXT    NOT NULL CHECK (next_date GLOB '[0-9][0-9][0-9][0-9]-[0-1][0-9]-[0-3][0-9]'),
	PRIMARY KEY (recurring_id, version),
	CHECK ((account_id IS NULL) = (action = 'book')),
	FOREIGN KEY (group_id, paid_by) REFERENCES expense_members(group_id, account_id)
) STRICT;
CREATE INDEX expense_recurring_changes_group ON expense_recurring_changes(group_id);

CREATE TABLE expense_recurring_change_shares (
	recurring_id TEXT    NOT NULL,
	version      INTEGER NOT NULL,
	group_id     TEXT    NOT NULL,
	account_id   TEXT    NOT NULL,
	amount       INTEGER NOT NULL CHECK (amount >= 0),
	PRIMARY KEY (recurring_id, version, account_id),
	FOREIGN KEY (recurring_id, version) REFERENCES expense_recurring_changes(recurring_id, version),
	FOREIGN KEY (group_id, account_id) REFERENCES expense_members(group_id, account_id)
) STRICT;

CREATE TABLE expense_visits (
	group_id   TEXT NOT NULL,
	account_id TEXT NOT NULL,
	seen_at    TEXT NOT NULL,
	opened_at  TEXT NOT NULL,
	PRIMARY KEY (group_id, account_id),
	FOREIGN KEY (group_id, account_id) REFERENCES expense_members(group_id, account_id)
) STRICT;

-- Append-only.
CREATE TRIGGER expense_changes_no_update BEFORE UPDATE ON expense_changes
BEGIN SELECT RAISE(ABORT, 'expense_changes: append-only'); END;
CREATE TRIGGER expense_changes_no_delete BEFORE DELETE ON expense_changes
BEGIN SELECT RAISE(ABORT, 'expense_changes: append-only'); END;
CREATE TRIGGER expense_change_shares_no_update BEFORE UPDATE ON expense_change_shares
BEGIN SELECT RAISE(ABORT, 'expense_change_shares: append-only'); END;
CREATE TRIGGER expense_change_shares_no_delete BEFORE DELETE ON expense_change_shares
BEGIN SELECT RAISE(ABORT, 'expense_change_shares: append-only'); END;
CREATE TRIGGER expense_recurring_changes_no_update BEFORE UPDATE ON expense_recurring_changes
BEGIN SELECT RAISE(ABORT, 'expense_recurring_changes: append-only'); END;
CREATE TRIGGER expense_recurring_changes_no_delete BEFORE DELETE ON expense_recurring_changes
BEGIN SELECT RAISE(ABORT, 'expense_recurring_changes: append-only'); END;
CREATE TRIGGER expense_recurring_change_shares_no_update BEFORE UPDATE ON expense_recurring_change_shares
BEGIN SELECT RAISE(ABORT, 'expense_recurring_change_shares: append-only'); END;
CREATE TRIGGER expense_recurring_change_shares_no_delete BEFORE DELETE ON expense_recurring_change_shares
BEGIN SELECT RAISE(ABORT, 'expense_recurring_change_shares: append-only'); END;

-- Nothing changes unrecorded: the version written must be recorded first,
-- with the same values.
CREATE TRIGGER expense_entries_recorded_insert AFTER INSERT ON expense_entries
WHEN NOT EXISTS (SELECT 1 FROM expense_changes c WHERE c.entry_id = NEW.id AND c.version = NEW.version AND c.group_id = NEW.group_id
	AND c.kind = NEW.kind AND c.date = NEW.date AND c.description = NEW.description AND c.category = NEW.category AND c.amount = NEW.amount
	AND c.currency = NEW.currency AND c.paid_by IS NEW.paid_by AND c.recurring_id IS NEW.recurring_id
	AND c.action = CASE WHEN NEW.recurring_id IS NULL THEN 'create' ELSE 'book' END)
BEGIN SELECT RAISE(ABORT, 'expense_entries: change not recorded'); END;
-- Not on recurring_id alone: ending a recurring expense sets it to NULL in
-- its booked entries (ON DELETE SET NULL); that is no change of the entry.
CREATE TRIGGER expense_entries_recorded_update
AFTER UPDATE OF group_id, kind, date, description, category, amount, currency, paid_by, version, updated_by, updated_at, deleted_at, deleted_by ON expense_entries
WHEN NOT EXISTS (SELECT 1 FROM expense_changes c WHERE c.entry_id = NEW.id AND c.version = NEW.version AND c.group_id = NEW.group_id
	AND c.kind = NEW.kind AND c.date = NEW.date AND c.description = NEW.description AND c.category = NEW.category AND c.amount = NEW.amount
	AND c.currency = NEW.currency AND c.paid_by IS NEW.paid_by
	AND c.action = CASE WHEN NEW.deleted_at IS NULL THEN 'update' ELSE 'delete' END
	AND c.account_id IS CASE WHEN NEW.deleted_at IS NULL THEN NEW.updated_by ELSE NEW.deleted_by END)
BEGIN SELECT RAISE(ABORT, 'expense_entries: change not recorded'); END;
CREATE TRIGGER expense_recurring_recorded_insert AFTER INSERT ON expense_recurring
WHEN NOT EXISTS (SELECT 1 FROM expense_recurring_changes c WHERE c.recurring_id = NEW.id AND c.version = NEW.version AND c.group_id = NEW.group_id
	AND c.action = 'create' AND c.description = NEW.description AND c.category = NEW.category AND c.amount = NEW.amount AND c.currency = NEW.currency
	AND c.paid_by = NEW.paid_by AND c.day = NEW.day AND c.next_date = NEW.next_date)
BEGIN SELECT RAISE(ABORT, 'expense_recurring: change not recorded'); END;
CREATE TRIGGER expense_recurring_recorded_update AFTER UPDATE ON expense_recurring
WHEN NOT EXISTS (SELECT 1 FROM expense_recurring_changes c WHERE c.recurring_id = NEW.id AND c.version = NEW.version AND c.group_id = NEW.group_id
	AND c.action IN ('update', 'book') AND c.description = NEW.description AND c.category = NEW.category AND c.amount = NEW.amount AND c.currency = NEW.currency
	AND c.paid_by = NEW.paid_by AND c.day = NEW.day AND c.next_date = NEW.next_date)
BEGIN SELECT RAISE(ABORT, 'expense_recurring: change not recorded'); END;
CREATE TRIGGER expense_recurring_recorded_delete BEFORE DELETE ON expense_recurring
WHEN NOT EXISTS (SELECT 1 FROM expense_recurring_changes c WHERE c.recurring_id = OLD.id AND c.version = OLD.version + 1 AND c.action = 'delete')
BEGIN SELECT RAISE(ABORT, 'expense_recurring: end not recorded'); END;
`
