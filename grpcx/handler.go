package grpcx

import (
	"context"

	"github.com/maadiii/hexa"
	"google.golang.org/grpc"
)

func H[
	GI, GO, SI, SO any,
	M Mapper[GI, GO, SI, SO],
	SVC func(*hexa.Context, SI) (SO, error),
](svc SVC, m M, methodName string) func(
	any,
	context.Context,
	func(any) error,
	grpc.UnaryServerInterceptor,
) (any, error) {
	return func(
		srv any,
		c context.Context,
		dec func(any) error,
		interceptor grpc.UnaryServerInterceptor,
	) (any, error) {
		ctx, ok := c.(*hexa.Context)
		if !ok {
			ctx = &hexa.Context{Context: c}
		}

		in := new(GI)
		if err := dec(in); err != nil {
			return nil, err
		}

		if interceptor == nil {
			return mapService(svc, m)(ctx, in)
		}

		info := &grpc.UnaryServerInfo{
			Server:     srv,
			FullMethod: methodName,
		}
		handler := func(ctx context.Context, req any) (any, error) {
			return mapService(svc, m)(ctx, in)
		}

		return interceptor(ctx, in, info, handler)
	}
}

func mapService[
	GI, GO, SI, SO any,
	M Mapper[GI, GO, SI, SO],
	SVC func(*hexa.Context, SI) (SO, error),
](svc SVC, m M) func(context.Context, *GI) (*GO, error) {
	return func(c context.Context, in *GI) (o *GO, err error) {
		si := m.ToDomain(in)

		ctx := c.(*hexa.Context) //nolint

		so, err := svc(ctx, si)
		if err != nil {
			return o, err
		}

		return m.FromDomain(so), nil
	}
}

type Mapper[GI, GO, SI, SO any] interface {
	ToDomain(*GI) SI
	FromDomain(SO) *GO
}
