package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tiliavir/allmend/internal/db"
	"github.com/tiliavir/allmend/internal/migrations"
)

// migratedTo opens a fresh database at the first n migration steps; up
// runs all steps (with a new backup directory each time).
func migratedTo(t *testing.T, n int) (d *sql.DB, up func() error) {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(dir, "allmend.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	all := migrations.All()
	if _, err := db.Migrate(ctx, d, all[:n], db.Options{BackupDir: filepath.Join(dir, "backup", "0")}); err != nil {
		t.Fatal(err)
	}
	runs := 0
	return d, func() error {
		runs++ // one backup per run, also within the same second
		_, err := db.Migrate(ctx, d, all, db.Options{BackupDir: filepath.Join(dir, "backup", strconv.Itoa(runs))})
		return err
	}
}

// execAll runs the statements on q; any error fails the test.
func execAll(t *testing.T, q interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}, stmts ...string) {
	t.Helper()
	for _, s := range stmts {
		if _, err := q.ExecContext(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// refused: q fails with an error containing msg.
func refused(t *testing.T, d *sql.DB, name, q, msg string) {
	t.Helper()
	if _, err := d.ExecContext(context.Background(), q); err == nil || !strings.Contains(err.Error(), msg) {
		t.Errorf("%s: not refused (%v)", name, err)
	}
}
