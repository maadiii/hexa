package uow

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maadiii/hexa"
	"github.com/maadiii/hexa/errors"
)

type Pgx struct {
	pool       *pgxpool.Pool
	maxRetries int
}

func NewPgx(pool *pgxpool.Pool, opts ...PgxOption) *Pgx {
	p := &Pgx{pool, 3}
	for _, o := range opts {
		o(p)
	}

	return p
}

func (p *Pgx) Do(ctx *hexa.Context, fn func(*hexa.Context) error, opts ...TxOptions) error {
	if tx, ok := ctx.Value(CtxTxKey{}).(pgx.Tx); ok && tx != nil {
		return fn(ctx)
	}

	txOpts := convertPgxTxOptions(opts...)

	for attemp := 0; ; attemp++ {
		err := p.once(ctx, fn, txOpts)
		if err == nil || attemp >= p.maxRetries || !isRetryable(err) {
			return err
		}
		if waitErr := backoff(ctx, attemp); waitErr != nil {
			return err
		}
	}
}

func (p *Pgx) once(ctx *hexa.Context, fn func(*hexa.Context) error, txOpts pgx.TxOptions) (err error) {
	tx, err := p.pool.BeginTx(ctx, txOpts)
	if err != nil {
		return
	}

	parent := ctx.Context
	ctx.Context = context.WithValue(parent, CtxTxKey{}, tx)
	defer func() { ctx.Context = parent }()

	defer func() {
		if r := recover(); r != nil {
			_ = rollback(tx)
			panic(r)
		}
	}()

	if err = fn(ctx); err != nil {
		if rbErr := rollback(tx); rbErr != nil {
			return errors.Join(err, rbErr)
		}

		return err
	}

	return tx.Commit(ctx)
}

func rollback(tx pgx.Tx) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) //nolint
	defer cancel()

	return tx.Rollback(ctx)
}

func isRetryable(err error) bool {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return pgErr.Code == "40001" || pgErr.Code == "40P01"
	}

	return false
}

func backoff(ctx context.Context, attempt int) error {
	d := time.Duration(attempt+1)*10*time.Millisecond +
		time.Duration(rand.IntN(10))*time.Millisecond
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type PgxOption func(*Pgx)

// WithMaxRetries: max retries of 40001 and 40P01
func WithMaxRetries(n int) PgxOption { return func(p *Pgx) { p.maxRetries = n } }

func convertPgxTxOptions(opts ...TxOptions) pgx.TxOptions {
	if len(opts) == 0 {
		return pgx.TxOptions{}
	}
	o := opts[0]

	var iso pgx.TxIsoLevel
	switch o.Isolation {
	case LevelSerializable:
		iso = pgx.Serializable
	case LevelRepeatableRead:
		iso = pgx.RepeatableRead
	case LevelReadCommitted:
		iso = pgx.ReadCommitted
	case LevelReadUncommitted:
		iso = pgx.ReadUncommitted
	}

	mode := pgx.ReadWrite
	if o.ReadOnly {
		mode = pgx.ReadOnly
	}

	return pgx.TxOptions{IsoLevel: iso, AccessMode: mode}
}
