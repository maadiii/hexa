package idempotency

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/maadiii/hexa/idempotency/idemdb"
)

type pgStore struct{ q idemdb.Querier }

func NewPgStore(pool *pgxpool.Pool) Store { return &pgStore{idemdb.New(pool)} }

func (p *pgStore) Claim(ctx context.Context, scope, key string, hash []byte) (bool, error) {
	n, err := p.q.ClaimKey(ctx, idemdb.ClaimKeyParams{Scope: scope, Key: key, RequestHash: hash})

	return n == 1, err
}

func (p *pgStore) Load(ctx context.Context, scope, key string) (Record, error) {
	r, err := p.q.GetKey(ctx, idemdb.GetKeyParams{Scope: scope, Key: key})
	if err != nil {
		return Record{}, err
	}

	return Record{Hash: r.RequestHash, Response: r.Response}, nil
}

func (p *pgStore) Complete(ctx context.Context, scope, key string, resp []byte) error {
	return p.q.CompleteKey(ctx, idemdb.CompleteKeyParams{Scope: scope, Key: key, Response: resp})
}
