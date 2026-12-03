package hexa

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

type Context struct {
	context.Context

	RequestID string

	Identity    Identity
	Logger      *zap.Logger
	Idempotency Idempotency
	Tx          pgx.Tx
}

type (
	Role        []string
	Permissions []string
)

type Identity struct {
	UserID      string
	Roles       Role
	Permissions Permissions
}

type Idempotency struct {
	Key      IdempotencyKey
	Response IdempotencyResponse
}

type IdempotencyKey struct {
	Scope       string
	Value       string
	Fingerprint []byte
}

type IdempotencyResponse struct {
	Status   int
	Body     []byte
	Replayed bool
}

type CachedIdempotencyResponse struct {
	Fingerprint []byte `json:"fingerprint"`
	Status      int    `json:"status"`
	Body        []byte `json:"body"`
}
