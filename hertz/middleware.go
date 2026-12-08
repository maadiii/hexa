package hertz

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/client"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/config"
	hertzErr "github.com/cloudwego/hertz/pkg/common/errors"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/go-playground/validator/v10"
	"github.com/hertz-contrib/reverseproxy"
	"github.com/maadiii/hexa"
	"github.com/maadiii/hexa/errors"
	"go.uber.org/zap"
)

// Context use &hexa.Context{} as context.Context in all middleware and handler funcs if
// be called at first server.Use as middleware.
func Context(c context.Context, rc *app.RequestContext) {
	c = &hexa.Context{Context: c}

	rc.Next(c)
}

func NoRouteAndNoMethod(s *server.Hertz) {
	s.NoRoute(func(c context.Context, ctx *app.RequestContext) {
		_ = ctx.AbortWithError(http.StatusNotFound, errors.NotFound("route"))
	})
	s.NoMethod(func(c context.Context, ctx *app.RequestContext) {
		_ = ctx.AbortWithError(
			http.StatusMethodNotAllowed,
			errors.WrapCK(nil, errors.CodeNotAllowed, "method"),
		)
	})
}

func SimpleRequestId(c context.Context, rc *app.RequestContext) { //nolint
	reqId := rc.GetHeader("X-Request-Id")

	err := errors.WrapCK(nil, errors.CodeBadRequest, "invalid request id")
	if len(reqId) > 64 { //nolint
		_ = rc.AbortWithError(http.StatusBadRequest, err)

		return
	}

	for i := range reqId {
		ch := reqId[i]

		switch {
		case ch >= 'a' && ch <= 'z':
		case ch >= 'A' && ch <= 'Z':
		case ch >= '0' && ch <= '9':
		case ch == '-' || ch == '_':
		default:
			// id := string(reqId)
			// rc.Request.SetHeader("X-Request-Id", id)
			// rc.Header("X-Request-Id", id)
			// ctx, _ := c.(*hexa.Context)
			// ctx.RequestID = id
			_ = rc.AbortWithError(http.StatusBadRequest, err)

			return
		}
	}

	id := string(reqId)
	rc.Request.SetHeader("X-Request-Id", id)
	rc.Header("X-Request-Id", id)
	ctx, _ := c.(*hexa.Context)
	ctx.RequestID = id

	rc.Next(ctx)
}

func AccessLog(logger *zap.Logger) app.HandlerFunc { //nolint
	return func(c context.Context, rc *app.RequestContext) {
		ctx := c.(*hexa.Context) //nolint

		base := logger.With(
			zap.String("method", string(rc.Method())),
			zap.String("path", string(rc.URI().Path())),
			zap.String("request_id", ctx.RequestID),
			zap.String("client_ip", rc.ClientIP()),
		)
		ctx.Logger = base
		start := time.Now()
		rc.Next(ctx)
		status := rc.Response.StatusCode()

		source := sourceSelf
		if v, ok := rc.Get(keyErrorSource); ok {
			source, _ = v.(string)
		}

		fields := []zap.Field{
			zap.String("user_id", ctx.Identity.UserID),
			zap.String("route", rc.FullPath()),
			zap.Int("status", status),
			zap.Duration("latency", time.Since(start)),
		}

		if source != sourceSelf {
			fields = append(fields, zap.String("source", source))
		}

		if v, ok := rc.Get(keyRemote); ok {
			fields = append(fields, zap.Any("remote", v))
		}

		if n := len(rc.Errors); n > 0 {
			fields = append(fields, zap.Error(rc.Errors[n-1].Unwrap()))
		}

		l := base.With(fields...)

		switch {
		case source == sourceTransport:
			l.Error("failed to reach remote service")
		case source == sourceRemote && status >= http.StatusInternalServerError:
			l.Error("remote service returned server error")
		case source == sourceRemote && status >= http.StatusBadRequest:
			l.Warn("remote service rejected request")
		case status >= http.StatusInternalServerError:
			l.Error("request failed")
		case status >= http.StatusBadRequest:
			l.Warn("request rejected")
		default:
			l.Info("request succeeded")
		}
	}
}

func Recover(c context.Context, rc *app.RequestContext) {
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Errorf("%s\n%s", r, debug.Stack())

			_ = rc.AbortWithError(http.StatusInternalServerError, err)
		}
	}()

	rc.Next(c)
}

func Idempotent(c context.Context, rc *app.RequestContext) {
	k := string(rc.GetHeader("Idempotency-Key"))
	if k == "" {
		err := errors.WrapCK(
			nil, errors.CodeBadRequest, "required Idempotency-Key header",
		)

		_ = rc.AbortWithError(errors.StatusOf(err), err)

		return
	}

	if len(k) > 255 { //nolint
		err := errors.WrapCK(
			nil, errors.CodeBadRequest, "invalid Idempotency-Key header",
		)

		_ = rc.AbortWithError(errors.StatusOf(err), err)

		return

	}

	hc, _ := c.(*hexa.Context)
	hc.IdempotencyKey = k

	rc.Next(c)
}

type Validator struct {
	validator *validator.Validate
}

func SetValidator(val *validator.Validate) config.Option {
	vd := &Validator{validator: val}

	return server.WithCustomValidatorFunc(func(r *protocol.Request, i any) error {
		if err := vd.Validate(i); err != nil {
			return errors.WrapCK(err, errors.CodeBadRequest, "invalid request")
		}

		return nil
	})
}

func (v *Validator) Validate(i any) error {
	return v.validator.Struct(i)
}

func Forward(target, serverName string, maxConnTimeout time.Duration) app.HandlerFunc { //nolint
	return func(c context.Context, rc *app.RequestContext) {
		rp, err := reverseproxy.NewSingleHostReverseProxy(target)
		if err != nil {
			_ = rc.AbortWithError(http.StatusInternalServerError, errors.Wrap(err))

			return
		}

		rc.Set(keyRemote, serverName)

		cli, err := client.NewClient(client.WithMaxConnWaitTimeout(maxConnTimeout))
		if err != nil {
			_ = rc.AbortWithError(http.StatusInternalServerError, errors.Wrap(err))

			return
		}

		rp.SetClient(cli)
		rp.SetClientBehavior(reverseproxy.ClientDoTimeout(maxConnTimeout))
		rp.SetModifyResponse(func(r *protocol.Response) error {
			rc.Set(keyErrorSource, sourceRemote)
			rc.Set(keyRemoteStatus, r.StatusCode())

			return nil
		})
		rp.SetErrorHandler(func(rc *app.RequestContext, err error) {
			err = errors.Wrap(err)
			rc.Set(keyErrorSource, sourceTransport)

			var netErr net.Error

			switch {
			case errors.Is(err, hertzErr.ErrTimeout):
				fallthrough
			case errors.Is(err, context.DeadlineExceeded):
				fallthrough
			case errors.As(err, &netErr) && netErr.Timeout():
				_ = rc.AbortWithError(http.StatusGatewayTimeout, err)
			case errors.Is(err, context.Canceled):
				_ = rc.AbortWithError(499, err) //nolint:mnd
			case errors.Is(err, hertzErr.ErrNoFreeConns):
				fallthrough
			case errors.Is(err, hertzErr.ErrConnectionClosed):
				_ = rc.AbortWithError(http.StatusServiceUnavailable, err)
			default:
				_ = rc.AbortWithError(http.StatusBadGateway, err)
			}
		})

		rp.ServeHTTP(c, rc)
	}
}

const (
	keyErrorSource  = "log.error_source"
	keyRemote       = "log.remote"
	keyRemoteStatus = "log.remote_status"
)

const (
	sourceSelf      = "self"
	sourceRemote    = "remote"
	sourceTransport = "transport"
)
