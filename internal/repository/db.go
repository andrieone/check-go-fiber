// Package repository contains all SQL. It knows nothing about HTTP.
package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX is satisfied by both *pgxpool.Pool and pgx.Tx, so the same repository
// methods work inside or outside a transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var (
	ErrNotFound      = errors.New("record not found")
	ErrNegativeStock = errors.New("stock would become negative")
	ErrOutOfRange    = errors.New("numeric value out of range")
)

// PostgreSQL error codes, see https://www.postgresql.org/docs/current/errcodes-appendix.html
const (
	pgCheckViolation    = "23514"
	pgNumericOutOfRange = "22003"
)

// translate turns driver errors into repository errors the service layer
// understands, so services never depend on PostgreSQL details.
func translate(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case pgErr.Code == pgCheckViolation && pgErr.ConstraintName == "products_stock_check":
			return ErrNegativeStock
		case pgErr.Code == pgNumericOutOfRange:
			return ErrOutOfRange
		}
	}
	return err
}
