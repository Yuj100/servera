package server

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pool is the database as the store uses it: with a context that carries a transaction
// (Store.atomically), everything asked of it is part of that transaction (ADR 0106).
type pool struct{ *pgxpool.Pool }

type txKey struct{}

func txOf(ctx context.Context) pgx.Tx {
	tx, _ := ctx.Value(txKey{}).(pgx.Tx)
	return tx
}

func (p pool) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if tx := txOf(ctx); tx != nil {
		return tx.Exec(ctx, sql, args...)
	}
	return p.Pool.Exec(ctx, sql, args...)
}

func (p pool) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if tx := txOf(ctx); tx != nil {
		return tx.Query(ctx, sql, args...)
	}
	return p.Pool.Query(ctx, sql, args...)
}

func (p pool) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if tx := txOf(ctx); tx != nil {
		return tx.QueryRow(ctx, sql, args...)
	}
	return p.Pool.QueryRow(ctx, sql, args...)
}

// Begin inside a transaction is a savepoint: what fails in it leaves the rest as it was.
func (p pool) Begin(ctx context.Context) (pgx.Tx, error) {
	if tx := txOf(ctx); tx != nil {
		return tx.Begin(ctx)
	}
	return p.Pool.Begin(ctx)
}

// within is ctx for the store's own reads and writes as part of a transaction that has begun.
func within(ctx context.Context, tx pgx.Tx) context.Context {
	return context.WithValue(ctx, txKey{}, tx)
}

// atomically runs fn so that everything the store does with the context fn is given is written
// together, or not at all. That context is for the store only, one call after another: a transaction
// is one connection, so nothing that starts goroutines or tells others (the hub, the live feed) may
// be given it.
func (s *Store) atomically(ctx context.Context, fn func(ctx context.Context) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}
