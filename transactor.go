package hexa

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maadiii/hexa/errors"
)

func Transactional[I, O any](
	fn func(context.Context, I) (O, error),
) func(
	t Transactor,
	opts ...TxOptions,
) func(context.Context, I) (O, error) {
	return func(t Transactor, opts ...TxOptions) func(context.Context, I) (O, error) {
		return func(ctx context.Context, in I) (o O, err error) {
			err = t.Do(ctx, func(ctx context.Context) (e error) {
				o, e = fn(ctx, in)

				return
			}, opts...)

			return
		}
	}
}

type Transactor interface {
	Do(ctx context.Context, fn func(context.Context) error, opts ...TxOptions) error
}

type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type CtxTxKey struct{}

type CtxDB struct{ pool *pgxpool.Pool }

func NewCtxDB(pool *pgxpool.Pool) CtxDB { return CtxDB{pool} }

func (d CtxDB) pick(ctx context.Context) DBTX {
	if tx, ok := ctx.Value(CtxTxKey{}).(pgx.Tx); ok && tx != nil {
		return tx
	}

	return d.pool
}

func (d CtxDB) Exec(ctx context.Context, q string, a ...any) (pgconn.CommandTag, error) {
	return d.pick(ctx).Exec(ctx, q, a...)
}

func (d CtxDB) Query(ctx context.Context, q string, a ...any) (pgx.Rows, error) {
	return d.pick(ctx).Query(ctx, q, a...)
}

func (d CtxDB) QueryRow(ctx context.Context, q string, a ...any) pgx.Row {
	return d.pick(ctx).QueryRow(ctx, q, a...)
}

// IsolationLevel is the transaction isolation level used in [TxOptions].
type IsolationLevel int

// Various isolation levels that drivers may support in [DB.BeginTx].
// If a driver does not support a given isolation level an error may be returned.
//
// See https://en.wikipedia.org/wiki/Isolation_(database_systems)#Isolation_levels.
const (
	LevelDefault IsolationLevel = iota
	LevelReadUncommitted
	LevelReadCommitted
	LevelWriteCommitted
	LevelRepeatableRead
	LevelSnapshot
	LevelSerializable
	LevelLinearizable
)

// String returns the name of the transaction isolation level.
func (i IsolationLevel) String() string {
	switch i {
	case LevelDefault:
		return "Default"
	case LevelReadUncommitted:
		return "Read Uncommitted"
	case LevelReadCommitted:
		return "Read Committed"
	case LevelWriteCommitted:
		return "Write Committed"
	case LevelRepeatableRead:
		return "Repeatable Read"
	case LevelSnapshot:
		return "Snapshot"
	case LevelSerializable:
		return "Serializable"
	case LevelLinearizable:
		return "Linearizable"
	default:
		return "IsolationLevel(" + strconv.Itoa(int(i)) + ")"
	}
}

var _ fmt.Stringer = LevelDefault

// TxOptions holds the transaction options to be used in [DB.BeginTx].
type TxOptions struct {
	// Isolation is the transaction isolation level.
	// If zero, the driver or database's default level is used.
	Isolation IsolationLevel
	ReadOnly  bool
}

func Serializable() TxOptions { return TxOptions{Isolation: LevelSerializable} }
func ReadOnly() TxOptions     { return TxOptions{ReadOnly: true} }
func InTx(ctx context.Context) bool {
	tx, ok := ctx.Value(CtxTxKey{}).(pgx.Tx)

	return ok && tx != nil
}

type PgxTx struct {
	pool       *pgxpool.Pool
	maxRetries int
}

func NewPgx(pool *pgxpool.Pool, opts ...PgxTxOption) *PgxTx {
	p := &PgxTx{pool, 3}
	for _, o := range opts {
		o(p)
	}

	return p
}

func (p *PgxTx) Do(ctx context.Context, fn func(context.Context) error, opts ...TxOptions) error {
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

func (p *PgxTx) once(ctx context.Context, fn func(context.Context) error, txOpts pgx.TxOptions) (err error) {
	tx, err := p.pool.BeginTx(ctx, txOpts)
	if err != nil {
		return
	}

	parent := ctx
	ctx = context.WithValue(parent, CtxTxKey{}, tx)
	defer func() { ctx = parent }()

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
		time.Duration(rand.IntN(10))*time.Millisecond //nolint
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type PgxTxOption func(*PgxTx)

// WithMaxRetries: max retries of 40001 and 40P01
func WithMaxRetries(n int) PgxTxOption { return func(p *PgxTx) { p.maxRetries = n } }

func convertPgxTxOptions(opts ...TxOptions) pgx.TxOptions {
	if len(opts) == 0 {
		return pgx.TxOptions{}
	}
	o := opts[0]

	var iso pgx.TxIsoLevel
	switch o.Isolation { //nolint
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
