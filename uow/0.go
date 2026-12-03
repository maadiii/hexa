package uow

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maadiii/hexa"
)

func Wrap[I, O any](
	t Transactor,
	fn func(*hexa.Context, I) (O, error),
	opts ...TxOptions,
) func(*hexa.Context, I) (O, error) {
	return func(ctx *hexa.Context, in I) (o O, err error) {
		err = t.Do(ctx, func(ctx *hexa.Context) (e error) {
			o, e = fn(ctx, in)

			return
		}, opts...)

		return
	}
}

type Transactor interface {
	Do(ctx *hexa.Context, fn func(*hexa.Context) error, opts ...TxOptions) error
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
