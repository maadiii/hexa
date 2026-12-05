package hexa

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

type Context struct {
	context.Context

	RequestID string

	Identity       Identity
	Logger         *zap.Logger
	IdempotencyKey string
	Tx             pgx.Tx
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
