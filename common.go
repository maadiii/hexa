package hexa

import (
	"context"

	"go.uber.org/zap"
)

type RequestIDCtxKey struct{}

func GetRequestIDFromContext(ctx context.Context) (string, bool) {
	v := ctx.Value(RequestIDCtxKey{})

	reqId, ok := v.(string)

	return reqId, ok
}

type LoggerCtxKey struct{}

func GetLoggerFromContext(ctx context.Context) (*zap.Logger, bool) {
	l := ctx.Value(LoggerCtxKey{})

	logger, ok := l.(*zap.Logger)

	return logger, ok
}

type GetUserIDFromContextFn func(ctx context.Context) string

type UserIDCtxKey struct{}
