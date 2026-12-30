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
	"github.com/maadiii/hexa/apperr"
	"github.com/pkg/errors"
	"go.uber.org/zap"
)

func NoRouteAndNoMethod(s *server.Hertz) {
	s.NoRoute(func(c context.Context, ctx *app.RequestContext) {
		ctx.AbortWithStatus(http.StatusNotFound)
	})
	s.NoMethod(func(c context.Context, ctx *app.RequestContext) {
		ctx.AbortWithStatus(http.StatusMethodNotAllowed)
	})
}

func SimpleRequestId(c context.Context, rc *app.RequestContext) { //nolint
	reqId := rc.GetHeader("X-Request-Id")

	err := errors.New("invalid request id")
	if len(reqId) > 64 { //nolint
		_ = rc.AbortWithError(http.StatusBadRequest, apperr.BadRequest(err))

		return
	}

	for i := range reqId {
		ch := reqId[i]

		switch {
		case ch >= 'a' && ch <= 'z',
			ch >= 'A' && ch <= 'Z',
			ch >= '0' && ch <= '9',
			ch == '-' || ch == '_':
		default:
			rc.Header("X-Request-Id", string(reqId))
			_ = rc.AbortWithError(http.StatusBadRequest, err)

			return
		}
	}

	id := string(reqId)
	rc.Request.SetHeader("X-Request-Id", id)
	rc.Header("X-Request-Id", id)
	c = context.WithValue(c, hexa.RequestIDCtxKey{}, id)

	rc.Next(c)
}

func AccessLog(logger *zap.Logger, getUserIdFromContextFn hexa.GetUserIDFromContextFn) app.HandlerFunc { //nolint
	return func(c context.Context, rc *app.RequestContext) {
		reqId, _ := hexa.GetRequestIDFromContext(c)

		base := logger.With(
			zap.String("method", string(rc.Method())),
			zap.String("path", string(rc.URI().Path())),
			zap.String("request_id", reqId),
			zap.String("client_ip", rc.ClientIP()),
		)

		c = context.WithValue(c, hexa.LoggerCtxKey{}, base)
		start := time.Now()
		rc.Next(c)
		status := rc.Response.StatusCode()

		source := sourceSelf
		if v, ok := rc.Get(keyErrorSource); ok {
			source, _ = v.(string)
		}

		fields := []zap.Field{
			zap.String("user_id", getUserIdFromContextFn(c)),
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

type Validator struct {
	validator *validator.Validate
}

func SetValidator(val *validator.Validate) config.Option {
	vd := &Validator{validator: val}

	return server.WithCustomValidatorFunc(func(r *protocol.Request, i any) error {
		if err := vd.Validate(i); err != nil {
			return apperr.BadRequest(errors.New("invalid request"))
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
			_ = rc.AbortWithError(http.StatusInternalServerError, errors.WithStack(err))

			return
		}

		rc.Set(keyRemote, serverName)

		cli, err := client.NewClient(client.WithMaxConnWaitTimeout(maxConnTimeout))
		if err != nil {
			_ = rc.AbortWithError(http.StatusInternalServerError, errors.WithStack(err))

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
			err = errors.WithStack(err)
			rc.Set(keyErrorSource, sourceTransport)

			var netErr net.Error

			switch {
			case errors.Is(err, hertzErr.ErrTimeout),
				errors.Is(err, context.DeadlineExceeded),
				errors.As(err, &netErr) && netErr.Timeout():
				_ = rc.AbortWithError(http.StatusGatewayTimeout, err)
			case errors.Is(err, context.Canceled):
				_ = rc.AbortWithError(499, err) //nolint:mnd
			case errors.Is(err, hertzErr.ErrNoFreeConns),
				errors.Is(err, hertzErr.ErrConnectionClosed):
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
