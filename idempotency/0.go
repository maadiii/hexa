package idempotency

import (
	"context"
)

type ctxKey struct{}

func WithKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, ctxKey{}, key)
}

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
	Claim(ctx context.Context, scope, key string, hash []byte) (bool, error)
	Load(ctx context.Context, scope, key string) (Record, error)
	Complete(ctx context.Context, scope, key string, response []byte) error
}

type (
	config struct{ optinal bool }
	Option func(*config)
)

func Optional() Option { return func(c *config) { c.optinal = true } }
