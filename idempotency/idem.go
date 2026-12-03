package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/maadiii/hexa"
	"github.com/maadiii/hexa/errors"
	"github.com/maadiii/hexa/uow"
)

func Wrap[I, O any](
	s Store,
	scope string,
	fn func(*hexa.Context, I) (O, error),
	opts ...Option,
) func(*hexa.Context, I) (O, error) {
	var cfg config
	for _, o := range opts {
		o(&cfg)
	}

	return func(ctx *hexa.Context, in I) (out O, err error) {
		key := KeyFrom(ctx.Context)
		if key == "" {
			if cfg.optinal {
				return fn(ctx, in)
			}

			return out, ErrKeyRequired
		}

		if !uow.InTx(ctx.Context) {
			return out, ErrNoTransaction
		}

		hash, err := fingerprint(in)
		if err != nil {
			return out, err
		}

		claimed, err := s.Claim(ctx.Context, scope, key, hash)
		if err != nil {
			return out, err
		}

		if !claimed {
			return replay[O](ctx.Context, s, scope, key, hash)
		}

		if out, err = fn(ctx, in); err != nil {
			return out, err
		}

		raw, err := json.Marshal(out)
		if err != nil {
			return out, errors.Wrap(err)
		}

		return out, s.Complete(ctx.Context, scope, key, raw)
	}
}

func replay[O any](ctx context.Context, s Store, scope, key string, hash []byte) (out O, err error) {
	rec, err := s.Load(ctx, scope, key)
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
