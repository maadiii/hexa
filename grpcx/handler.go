package grpcx

import (
	"context"

	"github.com/maadiii/hexa"
)

func MapService[
	GI, GO, SI, SO any,
	M Mapper[GI, GO, SI, SO],
	SVC func(*hexa.Context, SI) (SO, error),
](svc SVC, m M) func(context.Context, *GI) (*GO, error) {
	return func(c context.Context, in *GI) (o *GO, err error) {
		si := m.ToDomain(in)

		ctx, ok := c.(*hexa.Context)
		if !ok {
			ctx = &hexa.Context{Context: c}
		}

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
