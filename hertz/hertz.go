package hertz

import (
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/maadiii/hexa"
)

type Mapper[DI, DO, SI, SO any] interface {
	ToDomain(DI) SI
	FromDomain(SO) DO
}

// To use this method must add SetContext func as first middleware to hertz server
func H[
	DI, DO, SI, SO any,
	M Mapper[DI, DO, SI, SO],
	SVC func(*hexa.Context, SI) (SO, error),
](svc SVC, mp M, statusCode int) app.HandlerFunc {
	return func(c context.Context, rc *app.RequestContext) {
		di, err := bind[DI](rc)
		if err != nil {
			return
		}

		ctx, _ := c.(*hexa.Context)
		si := mp.ToDomain(di)
		so, err := svc(ctx, si)
		if err != nil {
			_ = rc.Error(err)
			rc.Abort()

			return
		}

		rc.JSON(statusCode, mp.FromDomain(so))
	}
}

func bind[T any](rc *app.RequestContext) (T, error) {
	var body T

	err := rc.BindAndValidate(&body)
	if err != nil {
		_ = rc.Error(err)
		rc.Abort()

		return body, err
	}

	return body, nil
}
