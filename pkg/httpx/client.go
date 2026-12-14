package httpx

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/logging"
	"github.com/prometheus/client_golang/prometheus"
)

var (
	ErrCircuitOpen  = errors.New("httpx: circuit breaker is open")
	ErrUpstreamBusy = errors.New("httpx: upstream concurrency limit reached")
)

// ClientConfig applies to a single downstream integration.
type ClientConfig struct {
	Timeout          time.Duration
	Budget           time.Duration
	MaxRetries       int // negative disables retry, otherwise at most one
	BackoffBase      time.Duration
	BackoffMax       time.Duration
	BreakerThreshold int // minimum observations and default consecutive failures
	BreakerWindow    time.Duration
	BreakerErrorRate float64
	BreakerOpenFor   time.Duration
	SlowCall         time.Duration
	MaxInFlight      int
	Retryable        func(*http.Request) bool // overrides the default policy for audited operations
	Transport        http.RoundTripper
	Direct           bool // bypass process proxy configuration for internal dependencies
	Integration      string
	Registry         prometheus.Registerer
}

func (c *ClientConfig) defaults() {
	if c.Timeout <= 0 {
		c.Timeout = 800 * time.Millisecond
	}
	if c.Budget <= 0 {
		c.Budget = 2*c.Timeout + 100*time.Millisecond
		if c.MaxRetries < 0 {
			c.Budget = c.Timeout
		}
	}
	if c.BackoffBase <= 0 {
		c.BackoffBase = 50 * time.Millisecond
	}
	if c.BackoffMax <= 0 {
		c.BackoffMax = time.Second
	}
	if c.BreakerThreshold <= 0 {
		c.BreakerThreshold = 5
	}
	if c.BreakerWindow <= 0 {
		c.BreakerWindow = 10 * time.Second
	}
	if c.BreakerErrorRate <= 0 || c.BreakerErrorRate > 1 {
		c.BreakerErrorRate = 1
	}
	if c.BreakerOpenFor <= 0 {
		c.BreakerOpenFor = 10 * time.Second
	}
	if c.MaxInFlight <= 0 {
		c.MaxInFlight = 32
	}
	if c.Retryable == nil {
		c.Retryable = safeMethod
	}
}

type Client struct {
	cfg  ClientConfig
	http *http.Client
	br   *breaker
	pool chan struct{}
	m    clientMetrics
}

func NewClient(cfg ClientConfig) *Client {
	cfg.defaults()
	if cfg.Transport == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if cfg.Direct {
			transport.Proxy = nil
		}
		transport.DialContext = (&net.Dialer{Timeout: min(cfg.Timeout, 500*time.Millisecond), KeepAlive: 30 * time.Second}).DialContext
		transport.ResponseHeaderTimeout = cfg.Timeout
		transport.MaxConnsPerHost = cfg.MaxInFlight
		transport.MaxIdleConnsPerHost = cfg.MaxInFlight
		cfg.Transport = transport
	}
	c := &Client{
		cfg: cfg, pool: make(chan struct{}, cfg.MaxInFlight),
		http: &http.Client{Timeout: cfg.Timeout, Transport: cfg.Transport, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		m: newClientMetrics(cfg),
	}
	c.br = &breaker{cfg: cfg, now: time.Now, opened: c.m.recordOpen}
	c.registerMetrics()
	return c
}

func (c *Client) Do(req *http.Request) (*http.Response, error) {
	caller := req.Context()
	ctx, cancel := context.WithTimeout(caller, c.cfg.Budget)
	req = req.Clone(ctx)
	propagate(ctx, req)
	canRetry := c.cfg.MaxRetries >= 0 && c.cfg.Retryable(req) &&
		(req.Body == nil || req.Body == http.NoBody || req.GetBody != nil)

	select {
	case c.pool <- struct{}{}:
		c.m.inflight.Inc()
	default:
		cancel()
		if req.Body != nil {
			req.Body.Close()
		}
		c.m.requests.WithLabelValues("saturated").Inc()
		return nil, ErrUpstreamBusy
	}
	finish := func() {
		cancel()
		c.m.inflight.Dec()
		<-c.pool
	}

	var delay time.Duration
	for attempt := 0; ; attempt++ {
		if attempt == 1 {
			if err := sleep(ctx, delay); err != nil {
				finish()
				return nil, err
			}
			if req.GetBody != nil {
				body, err := req.GetBody()
				if err != nil {
					finish()
					return nil, err
				}
				req.Body = body
			}
		}

		ticket, allowed := c.br.allow()
		if !allowed {
			if req.Body != nil {
				req.Body.Close()
			}
			finish()
			c.m.requests.WithLabelValues("open").Inc()
			return nil, ErrCircuitOpen
		}
		if attempt == 1 {
			c.m.retries.Inc()
		}
		start := time.Now()
		wire := req.Clone(ctx)
		// Replay of bodies is owned by this client and its explicit policy.
		wire.GetBody = nil
		resp, err := c.http.Do(wire)
		elapsed := time.Since(start)
		cancelled := err != nil && caller.Err() != nil
		failed := err != nil && !cancelled || resp != nil && resp.StatusCode >= 500
		slow := c.cfg.SlowCall > 0 && elapsed >= c.cfg.SlowCall
		c.br.record(ticket, failed || slow, cancelled)
		outcome := "response"
		if failed {
			outcome = "failure"
		} else if err != nil {
			outcome = "cancelled"
		}
		c.m.requests.WithLabelValues(outcome).Inc()
		c.m.latency.Observe(elapsed.Seconds())

		deadline, _ := ctx.Deadline()
		if canRetry && attempt == 0 && !ticket.probe && ctx.Err() == nil && c.br.state() == "closed" &&
			(err != nil || retryStatus(resp.StatusCode)) {
			delay = c.retryDelay(resp)
			if delay < time.Until(deadline) {
				if resp != nil {
					resp.Body.Close()
				}
				continue
			}
		}

		if err != nil {
			finish()
			return nil, err
		}
		resp.Body = &releaseBody{ReadCloser: resp.Body, release: finish}
		return resp, nil
	}
}

type releaseBody struct {
	io.ReadCloser
	release func()
	once    sync.Once
}

func (b *releaseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}

func (c *Client) retryDelay(resp *http.Response) time.Duration {
	base := min(c.cfg.BackoffBase, c.cfg.BackoffMax)
	jitter := base/2 + time.Duration(rand.Int64N(int64(base/2)+1))
	if resp == nil {
		return jitter
	}
	value := resp.Header.Get("Retry-After")
	if n, err := strconv.ParseUint(value, 10, 31); err == nil {
		return max(jitter, time.Duration(n)*time.Second)
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(jitter, time.Until(date))
	}
	return jitter
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}

func safeMethod(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func retryStatus(code int) bool {
	return code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

func propagate(ctx context.Context, req *http.Request) {
	if id := logging.RequestID(ctx); id != "" && req.Header.Get(HeaderRequestID) == "" {
		req.Header.Set(HeaderRequestID, id)
	}
	if t := logging.TraceID(ctx); t != "" && req.Header.Get("traceparent") == "" {
		req.Header.Set("traceparent", "00-"+t+"-"+randHex(8)+"-01")
	}
}
