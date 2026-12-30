package hexa

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/maadiii/hexa/idempotency"
	"github.com/pkg/errors"
)

func Idempotency(c context.Context, rc *app.RequestContext) {
	k := string(rc.GetHeader("Idempotency-Key"))
	if k == "" {
		rc.AbortWithStatusJSON(
			http.StatusBadRequest,
			map[string]string{"ERROR": "required Idempotency-Key header"},
		)

		return
	}

	if len(k) > 255 { //nolint
		rc.AbortWithStatusJSON(
			http.StatusBadRequest,
			map[string]string{"ERROR": "invalid Idempotency-Key header"},
		)

		return

	}

	c = context.WithValue(c, IdempKey{}, k)

	rc.Next(c)
}

func Idempotent[I, O any]( //nolint
	fn func(context.Context, I) (O, error),
) func(
	s IdempotencyStore, caller IdempotencyCallerFn,
	scope string,
	opts ...IdempotencyOption,
) func(context.Context, I) (O, error) {
	return func(
		s IdempotencyStore, caller IdempotencyCallerFn,
		scope string, opts ...IdempotencyOption,
	) func(context.Context, I) (O, error) {
		var cfg idemConfig
		for _, o := range opts {
			o(&cfg)
		}

		return func(ctx context.Context, in I) (out O, err error) {
			callerID, ok := caller(ctx)
			if !ok {
				if cfg.optinal {
					return fn(ctx, in)
				}

				return out, ErrEmptyCaller
			}

			v := ctx.Value(IdempKey{})
			idemoptencyKey, ok := v.(string)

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
				ctx, scope, callerID, idemoptencyKey, hash,
			)
			if err != nil {
				return out, err
			}

			if !claimed {
				return replay[O](
					ctx, s, scope, callerID, idemoptencyKey, hash,
				)
			}

			if out, err = fn(ctx, in); err != nil {
				return out, err
			}

			raw, err := json.Marshal(out)
			if err != nil {
				return out, errors.WithStack(err)
			}

			return out, s.Complete(
				ctx, scope, callerID, idemoptencyKey, raw,
			)
		}
	}
}

func replay[O any](
	ctx context.Context,
	s IdempotencyStore,
	scope, ownerID, key string,
	hash []byte,
) (out O, err error) {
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
		return nil, errors.WithStack(err)
	}
	h := sha256.Sum256(b)

	return h[:], nil
}

var (
	ErrKeyRequired   = errors.New("required idempotency key")
	ErrKeyReused     = errors.New("reused idempotency key")
	ErrEmptyCaller   = errors.New("empty caller")
	ErrNoTransaction = errors.New("invalid transaction")
)

type idemRecord struct {
	Hash     []byte
	Response []byte
}

type IdempotencyStore interface {
	// Claim: 'true' means this request has become the owner of the key, 'false' means the key has already been commited.
	Claim(ctx context.Context, scope, ownerID, key string, hash []byte) (bool, error)
	Load(ctx context.Context, scope, ownerID, key string) (idemRecord, error)
	Complete(ctx context.Context, scope, ownerID, key string, response []byte) error
}

type (
	idemConfig        struct{ optinal bool }
	IdempotencyOption func(*idemConfig)
)

func OptionalIdempotency() IdempotencyOption { return func(c *idemConfig) { c.optinal = true } }

type IdempotencyCallerFn func(context.Context) (string, bool)

type idemPgStore struct{ q idempotency.Querier }

func NewIdempotencyStore(dbtx DBTX) IdempotencyStore { return &idemPgStore{idempotency.New(dbtx)} }

func (p *idemPgStore) Claim(ctx context.Context, scope, ownerID, key string, hash []byte) (bool, error) {
	n, err := p.q.ClaimKey(ctx, idempotency.ClaimKeyParams{Scope: scope, OwnerID: ownerID, Key: key, RequestHash: hash})
	if err != nil {
		err = errors.WithStack(err)
	}

	return n == 1, err
}

func (p *idemPgStore) Load(ctx context.Context, scope, ownerID, key string) (idemRecord, error) {
	r, err := p.q.GetKey(ctx, idempotency.GetKeyParams{Scope: scope, OwnerID: ownerID, Key: key})
	if err != nil {
		return idemRecord{}, errors.WithStack(err)
	}

	return idemRecord{Hash: r.RequestHash, Response: r.Response}, nil
}

func (p *idemPgStore) Complete(ctx context.Context, scope, ownerID, key string, resp []byte) error {
	err := p.q.CompleteKey(ctx, idempotency.CompleteKeyParams{Scope: scope, OwnerID: ownerID, Key: key, Response: resp})
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

type IdempKey struct{}
