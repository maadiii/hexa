package grpcx

import (
	"context"
	"strings"

	"github.com/maadiii/gojwt"
	"github.com/maadiii/hexa"
	"github.com/maadiii/hexa/errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func Auth(jwt Jwt) Middleware {
	return func(mh grpc.MethodHandler) grpc.MethodHandler {
		return func(
			srv any, c context.Context, dec func(any) error,
			interceptor grpc.UnaryServerInterceptor,
		) (any, error) {
			values := metadata.ValueFromIncomingContext(c, "authorization")
			if len(values) != 1 || !strings.Contains(values[0], "Bearer") {
				return errorHandler(errors.Unauthorized())(srv, c, dec, interceptor)
			}

			_, token, found := strings.Cut(values[0], " ")
			if !found || token == "" {
				return errorHandler(errors.Unauthorized())(srv, c, dec, interceptor)
			}

			claims, err := jwt.ValidateAccess(c, token)
			if err != nil {
				return errorHandler(errors.Unauthorized())(srv, c, dec, interceptor)
			}

			ctx := &hexa.Context{Context: c} //nolint
			ctx.Identity = hexa.Identity{UserID: claims.Subject}

			return mh(srv, ctx, dec, interceptor)
		}
	}
}

func Idempotent(mh grpc.MethodHandler) grpc.MethodHandler {
	return func(
		srv any, c context.Context, dec func(any) error,
		interceptor grpc.UnaryServerInterceptor,
	) (any, error) {
		md, _ := metadata.FromIncomingContext(c)
		k := first(md, mdIdempotencyKey)

		var err error
		switch {
		case k == "":
			err = errors.ToGRPC(errors.WrapCK(
				nil, errors.CodeBadRequest, "required idempotency-key metadata",
			))
		case len(k) > maxIdemKeyLen:
			err = errors.ToGRPC(errors.WrapCK(
				nil, errors.CodeBadRequest, "invalid idempotency-key metadata",
			))
		}
		if err != nil {
			return errorHandler(err)(srv, c, dec, interceptor)
		}

		ctx, ok := c.(*hexa.Context) //nolint
		if !ok {
			ctx = &hexa.Context{Context: c}
		}
		ctx.IdempotencyKey = k

		return mh(srv, ctx, dec, interceptor)
	}
}

type Middleware func(grpc.MethodHandler) grpc.MethodHandler

type Jwt interface {
	ValidateAccess(ctx context.Context, signed string) (*gojwt.JwtClaims, error)
}

func errorHandler(err error) grpc.MethodHandler {
	return func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
		return nil, err
	}
}
