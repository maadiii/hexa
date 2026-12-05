package idempotency

import (
	"context"

	"github.com/maadiii/hexa/errors"
	"github.com/maadiii/hexa/idempotency/idemdb"
	"github.com/maadiii/hexa/uow"
)

type pgStore struct{ q idemdb.Querier }

func NewPgStore(dbtx uow.DBTX) Store { return &pgStore{idemdb.New(dbtx)} }

func (p *pgStore) Claim(ctx context.Context, scope, ownerID, key string, hash []byte) (bool, error) {
	n, err := p.q.ClaimKey(ctx, idemdb.ClaimKeyParams{Scope: scope, OwnerID: ownerID, Key: key, RequestHash: hash})
	if err != nil {
		err = errors.Wrap(err)
	}

	return n == 1, err
}

func (p *pgStore) Load(ctx context.Context, scope, ownerID, key string) (Record, error) {
	r, err := p.q.GetKey(ctx, idemdb.GetKeyParams{Scope: scope, OwnerID: ownerID, Key: key})
	if err != nil {
		return Record{}, errors.Wrap(err)
	}

	return Record{Hash: r.RequestHash, Response: r.Response}, nil
}

func (p *pgStore) Complete(ctx context.Context, scope, ownerID, key string, resp []byte) error {
	err := p.q.CompleteKey(ctx, idemdb.CompleteKeyParams{Scope: scope, OwnerID: ownerID, Key: key, Response: resp})
	if err != nil {
		return errors.Wrap(err)
	}

	return nil
}
