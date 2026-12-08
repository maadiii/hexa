package grpcx

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"runtime/debug"
	"time"

	"buf.build/go/protovalidate"
	"github.com/maadiii/hexa"
	"github.com/maadiii/hexa/errors"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func Recover(logger *zap.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("%s\n%s", r, debug.Stack())
			}
		}()

		return handler(ctx, req)
	}
}

func ContextInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		return handler(&hexa.Context{Context: ctx}, req)
	}
}

func RequestIDInterceptor() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		hc, ok := ctx.(*hexa.Context)
		if !ok {
			return handler(ctx, req)
		}

		md, _ := metadata.FromIncomingContext(ctx)
		id := first(md, mdRequestID)

		if !validRequestID(id) {
			return nil, errors.ToGRPC(
				errors.WrapCK(nil, errors.CodeBadRequest, "invalid request id"),
			)
		}

		id = rand.Text()
		hc.RequestID = id
		_ = grpc.SetHeader(hc, metadata.Pairs(mdRequestID, id))

		return handler(hc, req)
	}
}

func AccessLogInterceptor(logger *zap.Logger) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		hc, ok := ctx.(*hexa.Context)
		if !ok {
			return handler(ctx, req)
		}

		base := logger.With(
			zap.String("method", info.FullMethod),
			zap.String("request_id", hc.RequestID),
			zap.String("client_ip", peerIP(ctx)),
		)
		hc.Logger = base

		start := time.Now()
		resp, err := handler(hc, req)

		code := status.Code(err)
		fields := []zap.Field{
			zap.String("user_id", hc.Identity.UserID),
			zap.String("grpc_code", code.String()),
			zap.Duration("latency", time.Since(start)),
		}

		if err != nil {
			fields = append(fields, zap.Error(err))
		}

		l := base.With(fields...)

		switch {
		case err == nil:
			l.Info("request succeeded")
		case isServerFault(code):
			l.Error("request failed")
		default:
			l.Warn("request rejected")
		}

		return resp, err
	}
}

func IdempotentInterceptor(required map[string]bool) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		if !required[info.FullMethod] {
			return handler(ctx, req)
		}

		md, _ := metadata.FromIncomingContext(ctx)
		k := first(md, mdIdempotencyKey)

		switch {
		case k == "":
			return nil, errors.ToGRPC(errors.WrapCK(
				nil, errors.CodeBadRequest, "required idempotency-key metadata",
			))
		case len(k) > maxIdemKeyLen:
			return nil, errors.ToGRPC(errors.WrapCK(
				nil, errors.CodeBadRequest, "invalid idempotency-key metadata",
			))
		}

		hc := ctx.(*hexa.Context) //nolint
		hc.IdempotencyKey = k

		return handler(ctx, req)
	}
}

func ProtoValidatorInterceptor(v protovalidate.Validator) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		msg, ok := req.(proto.Message)
		if !ok {
			return handler(ctx, req)
		}

		if err := v.Validate(msg); err != nil {
			return nil, errors.ToGRPC(
				errors.WrapCK(err, errors.CodeBadRequest, "invalid request"),
			)
		}

		return handler(ctx, req)
	}
}

func isServerFault(c codes.Code) bool {
	switch c { //nolint
	case codes.Internal, codes.Unknown, codes.DataLoss,
		codes.Unavailable, codes.DeadlineExceeded:
		return true
	default:
		return false
	}
}

func peerIP(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return ""
	}

	host, _, err := net.SplitHostPort(p.Addr.String())
	if err != nil {
		return p.Addr.String()
	}

	return host
}

func validRequestID(id string) bool { //nolint
	if len(id) > maxRequestIDLen {
		return false
	}

	for i := range id {
		ch := id[i]

		switch {
		case ch >= 'a' && ch <= 'z':
		case ch >= 'A' && ch <= 'Z':
		case ch >= '0' && ch <= '9':
		case ch == '-' || ch == '_':
		default:
			return false
		}
	}

	return true
}

func first(md metadata.MD, key string) string {
	if v := md.Get(key); len(v) > 0 {
		return v[0]
	}

	return ""
}

const (
	mdRequestID      = "x-request-id"
	mdIdempotencyKey = "idempotency-key"
	maxRequestIDLen  = 64
	maxIdemKeyLen    = 255
)
