package store

import (
	"context"
	"database/sql"
)

// constSQL is SQL text fixed at compile time. String constants (literals
// and concatenations of constants) convert to it implicitly; a string
// computed at run time would need an explicit conversion, which
// TestSQLIsConstant forbids. So request data reaches SQL only as bound
// arguments, also where a query is put together from column lists.
type constSQL string

func query(ctx context.Context, q querier, text constSQL, args ...any) (*sql.Rows, error) {
	return q.QueryContext(ctx, string(text), args...)
}

func queryRow(ctx context.Context, q querier, text constSQL, args ...any) *sql.Row {
	return q.QueryRowContext(ctx, string(text), args...)
}

func exec(ctx context.Context, q querier, text constSQL, args ...any) (sql.Result, error) {
	return q.ExecContext(ctx, string(text), args...)
}
