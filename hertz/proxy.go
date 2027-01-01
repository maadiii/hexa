// Package proxy implements a production-oriented reverse proxy handler for Hertz.
package hertz

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/client"
	"github.com/cloudwego/hertz/pkg/common/config"
	hertzErr "github.com/cloudwego/hertz/pkg/common/errors"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/network"
	"github.com/cloudwego/hertz/pkg/network/standard"
	"github.com/cloudwego/hertz/pkg/protocol"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/hertz-contrib/reverseproxy"
	"github.com/pkg/errors"
	"github.com/sony/gobreaker"
)

// New builds a handler. The client and its connection pool are shared by all requests.
func NewProxy(cfg *GatewayConfig) (app.HandlerFunc, error) {
	u, err := url.Parse(cfg.Target)
	if err != nil {
		return nil, errors.Wrap(err, "parse target")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" {
		err = fmt.Errorf("invalid target %q: want http(s)://host[:port][/path]", cfg.Target)

		return nil, errors.WithStack(err)
	}

	rp, err := newProxy(cfg)
	if err != nil {
		return nil, err
	}

	rp.SetClientBehavior(reverseproxy.ClientDoTimeout(orDefault(cfg.RequestTimeout, 15*time.Second))) //nolint:mnd
	rp.SetErrorHandler(handleError)

	// Re-escape the path: the default director turns an encoded "?" into a query separator.
	rp.SetDirector(setDirector(u))

	breaker := breaker(cfg)
	slots := make(chan struct{}, orDefault(cfg.MaxInFlight, 256)) //nolint:mnd

	return proxyHandler(rp, cfg, slots, breaker), nil
}

func proxyHandler(
	rp *reverseproxy.ReverseProxy,
	cfg *GatewayConfig,
	slots chan struct{},
	breaker *gobreaker.TwoStepCircuitBreaker,
) app.HandlerFunc {
	return func(c context.Context, rc *app.RequestContext) {
		rc.Set(keyRemote, cfg.ServerName)

		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			reject(rc, "too many requests in flight")

			return
		}

		done, err := breaker.Allow()
		if err != nil {
			reject(rc, "upstream temporarily disabled")

			return
		}

		setForwardedHeaders(rc)
		rp.ServeHTTP(c, rc)

		status := rc.Response.StatusCode()
		done(
			status != consts.StatusBadGateway &&
				status != consts.StatusServiceUnavailable &&
				status != consts.StatusGatewayTimeout,
		)

		if rc.GetString(keyErrorSource) != sourceTransport {
			rc.Set(keyErrorSource, sourceRemote)
			rc.Set(keyRemoteStatus, status)
		}
	}
}

// GatewayConfig configures a single upstream. Zero durations and limits use defaults.
type GatewayConfig struct {
	Target     string // e.g. https://api.internal:8443/base
	ServerName string // used in logs

	DialTimeout     time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	RequestTimeout  time.Duration // overall limit for one upstream call
	ConnWaitTimeout time.Duration // wait for a free pooled connection
	IdleConnTimeout time.Duration
	MaxConnsPerHost int

	MaxInFlight      int           // concurrent requests before shedding load
	MaxResponseBytes int           // responses are buffered, so they must be capped
	BreakerFailures  uint32        // consecutive failures that open the circuit
	BreakerOpenFor   time.Duration // how long it stays open
}

func orDefault[T comparable](v, def T) T {
	var zero T
	if v == zero {
		return def
	}

	return v
}

func reject(c *app.RequestContext, msg string) {
	c.Set(keyErrorSource, sourceSelf)
	c.Response.Header.Set("Retry-After", "1")
	c.String(consts.StatusServiceUnavailable, msg)
	c.Abort()
}

func trimSlash(s string) string {
	if len(s) > 0 && s[len(s)-1] == '/' {
		return s[:len(s)-1]
	}

	return s
}

// setForwardedHeaders assumes this proxy is the edge: client-supplied values are not trusted.
func setForwardedHeaders(c *app.RequestContext) {
	h := &c.Request.Header
	h.Del("Forwarded")
	h.Del("X-Forwarded-For") // reverseproxy adds the peer IP
	h.Del("X-Real-IP")

	proto := "http"
	if _, ok := c.GetConn().(network.ConnTLSer); ok {
		proto = "https"
	}
	h.Set("X-Forwarded-Host", string(c.Request.Host()))
	h.Set("X-Forwarded-Proto", proto)
}

func handleError(c *app.RequestContext, err error) {
	status, msg := classify(err)
	c.Set(keyErrorSource, sourceTransport)
	_ = c.Error(errors.WithStack(err)) // for logs only, never sent to the client

	c.Response.Reset()
	c.String(status, msg)
	c.Abort()
}

func classify(err error) (int, string) {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return statusClientClosedRequest, "client closed request"
	case errors.Is(err, hertzErr.ErrNoFreeConns):
		return consts.StatusServiceUnavailable, "upstream busy"
	case errors.Is(err, hertzErr.ErrTimeout),
		errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout():
		return consts.StatusGatewayTimeout, "upstream timeout"
	default:
		return consts.StatusBadGateway, "upstream unavailable"
	}
}

func newProxy(cfg *GatewayConfig) (*reverseproxy.ReverseProxy, error) {
	maxBody := orDefault(cfg.MaxResponseBytes, 10<<20) //nolint:mnd

	rp, err := reverseproxy.NewSingleHostReverseProxy(cfg.Target,
		client.WithDialer(standard.NewDialer()),                                        // TLS support
		client.WithDialTimeout(orDefault(cfg.DialTimeout, 2*time.Second)),              //nolint:mnd
		client.WithClientReadTimeout(orDefault(cfg.ReadTimeout, 10*time.Second)),       //nolint:mnd
		client.WithWriteTimeout(orDefault(cfg.WriteTimeout, 10*time.Second)),           //nolint:mnd
		client.WithMaxConnWaitTimeout(orDefault(cfg.ConnWaitTimeout, time.Second)),     //nolint:mnd
		client.WithMaxIdleConnDuration(orDefault(cfg.IdleConnTimeout, 90*time.Second)), //nolint:mnd
		client.WithMaxConnsPerHost(orDefault(cfg.MaxConnsPerHost, 512)),                //nolint:mnd
		config.ClientOption{F: func(o *config.ClientOptions) { o.MaxResponseBodySize = maxBody }},
	)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return rp, nil
}

func setDirector(u *url.URL) func(req *protocol.Request) {
	return func(req *protocol.Request) {
		uri := req.URI()
		out := *u
		out.RawPath = ""
		out.Path = string(uri.Path())
		if base := u.Path; base != "" && base != "/" {
			out.Path = trimSlash(base) + out.Path
		}
		out.RawQuery = string(uri.QueryString())
		req.SetRequestURI(out.String())
		req.Header.SetHostBytes([]byte(u.Host))
	}
}

func breaker(cfg *GatewayConfig) *gobreaker.TwoStepCircuitBreaker {
	failures := orDefault(cfg.BreakerFailures, 10) //nolint:mnd

	return gobreaker.NewTwoStepCircuitBreaker(gobreaker.Settings{
		Name:        cfg.ServerName,
		Timeout:     orDefault(cfg.BreakerOpenFor, 10*time.Second), //nolint:mnd
		ReadyToTrip: func(n gobreaker.Counts) bool { return n.ConsecutiveFailures >= failures },
		OnStateChange: func(name string, from, to gobreaker.State) {
			hlog.Warnf("circuit %q: %s -> %s", name, from, to)
		},
	})
}

const (
	keyErrorSource  = "log.error_source"
	keyRemote       = "log.remote"
	keyRemoteStatus = "log.remote_status"

	sourceSelf      = "self"
	sourceRemote    = "remote"
	sourceTransport = "transport"

	statusClientClosedRequest = 499
)
