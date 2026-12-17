package hexa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/maadiii/hexa/errors"
	"github.com/maadiii/hexa/idempotency"
	"github.com/maadiii/hexa/uow"
)

func Idempotent[I, O any]( //nolint
	s Store, caller CallerFn,
	scope string,
	fn func(context.Context, I) (O, error),
	opts ...Option,
) func(context.Context, I) (O, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}

	return func(ctx context.Context, in I) (out O, err error) {
		ownerID, ok := caller(ctx)
		if !ok {
			return out, errors.Unauthorized()
		}

		idemoptencyKey, ok := GetKeyFromContext(ctx)
		if !ok || idemoptencyKey == "" {
			if cfg.optinal {
				return fn(ctx, in)
			}

			return out, ErrKeyRequired
		}

		if !InTx(ctx) {
			return out, ErrNoTransaction
		}

		hash, err := fingerprint(in)
		if err != nil {
			return out, err
		}

		claimed, err := s.Claim(
			ctx, scope, ownerID, idemoptencyKey, hash,
		)
		if err != nil {
			return out, err
		}

		if !claimed {
			return replay[O](
				ctx, s, scope, ownerID, idemoptencyKey, hash,
			)
		}

		if out, err = fn(ctx, in); err != nil {
			return out, err
		}

		raw, err := json.Marshal(out)
		if err != nil {
			return out, errors.Wrap(err)
		}

		return out, s.Complete(
			ctx, scope, ownerID, idemoptencyKey, raw,
		)
	}
}

func replay[O any](ctx context.Context, s Store, scope, ownerID, key string, hash []byte) (out O, err error) {
	rec, err := s.Load(ctx, scope, ownerID, key)
	if err != nil {
		return out, err
	}
	if !bytes.Equal(rec.Hash, hash) {
		return out, ErrKeyReused
	}

	err = json.Unmarshal(rec.Response, &out)

	return out, err
}

func fingerprint(in any) ([]byte, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return nil, errors.Wrap(err)
	}
	h := sha256.Sum256(b)

	return h[:], nil
}

var (
	ErrKeyRequired   = errors.WrapCK(nil, errors.CodeBadRequest, "required idempotency key")
	ErrKeyReused     = errors.WrapCK(nil, errors.CodeBadRequest, "reused idempotency key")
	ErrNoTransaction = errors.WrapCK(nil, errors.CodeInternal, "invalid transaction")
)

type ctxKey struct{}

func KeyFrom(ctx context.Context) string {
	k, _ := ctx.Value(ctxKey{}).(string)

	return k
}

type Record struct {
	Hash     []byte
	Response []byte
}

type Store interface {
	// Claim: 'true' means this request has become the owner of the key, 'false' means the key has already been commited.
	Claim(ctx context.Context, scope, ownerID, key string, hash []byte) (bool, error)
	Load(ctx context.Context, scope, ownerID, key string) (Record, error)
	Complete(ctx context.Context, scope, ownerID, key string, response []byte) error
}

type (
	config struct{ optinal bool }
	Option func(*config)
)

func Optional() Option { return func(c *config) { c.optinal = true } }

type CallerFn func(context.Context) (string, bool)

type idempotencyKey struct{}

func GetKeyFromContext(ctx context.Context) (string, bool) {
	v := ctx.Value(idempotencyKey{})

	value, ok := v.(string)

	return value, ok
}

type pgStore struct{ q idempotency.Querier }

func NewPgStore(dbtx uow.DBTX) Store { return &pgStore{idempotency.New(dbtx)} }

func (p *pgStore) Claim(ctx context.Context, scope, ownerID, key string, hash []byte) (bool, error) {
	n, err := p.q.ClaimKey(ctx, idempotency.ClaimKeyParams{Scope: scope, OwnerID: ownerID, Key: key, RequestHash: hash})
	if err != nil {
		err = errors.Wrap(err)
	}

	return n == 1, err
}

func (p *pgStore) Load(ctx context.Context, scope, ownerID, key string) (Record, error) {
	r, err := p.q.GetKey(ctx, idempotency.GetKeyParams{Scope: scope, OwnerID: ownerID, Key: key})
	if err != nil {
		return Record{}, errors.Wrap(err)
	}

	return Record{Hash: r.RequestHash, Response: r.Response}, nil
}

func (p *pgStore) Complete(ctx context.Context, scope, ownerID, key string, resp []byte) error {
	err := p.q.CompleteKey(ctx, idempotency.CompleteKeyParams{Scope: scope, OwnerID: ownerID, Key: key, Response: resp})
	if err != nil {
		return errors.Wrap(err)
	}

	return nil
}
