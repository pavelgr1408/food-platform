package httpx

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type clientMetrics struct {
	requests          *prometheus.CounterVec
	latency           *prometheus.HistogramVec
	active            prometheus.Gauge
	connectionWait    *prometheus.HistogramVec
	retries, rejected prometheus.Counter
}

func newClientMetrics() *clientMetrics {
	return &clientMetrics{
		requests:       prometheus.NewCounterVec(prometheus.CounterOpts{Name: "http_client_requests_total", Help: "Outbound HTTP attempts by status or transport outcome."}, []string{"result"}),
		latency:        prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_client_request_duration_seconds", Help: "Outbound HTTP duration until response headers or error."}, []string{"result"}),
		connectionWait: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "http_client_connection_acquire_duration_seconds", Help: "Time from requesting a connection until acquisition, including dialing when needed."}, []string{"reused"}),
		active:         prometheus.NewGauge(prometheus.GaugeOpts{Name: "http_client_requests_in_flight", Help: "Outbound HTTP attempts awaiting headers."}),
		retries:        prometheus.NewCounter(prometheus.CounterOpts{Name: "http_client_retries_total", Help: "Additional outbound attempts."}),
		rejected:       prometheus.NewCounter(prometheus.CounterOpts{Name: "http_client_circuit_rejections_total", Help: "Requests rejected by circuit breaker."}),
	}
}

// RegisterMetrics uses an explicitly configured dependency name, never a URL.
func (c *Client) RegisterMetrics(reg prometheus.Registerer, dependency string) *Client {
	r := prometheus.WrapRegistererWith(prometheus.Labels{"dependency": dependency}, reg)
	m := newClientMetrics()
	r.MustRegister(m.requests, m.latency, m.active, m.connectionWait, m.retries, m.rejected,
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "http_client_circuit_open", Help: "Circuit breaker open or half-open."}, func() float64 {
			c.br.mu.Lock()
			defer c.br.mu.Unlock()
			if c.br.open {
				return 1
			}
			return 0
		}))
	c.metrics = m
	return c
}

func (c *Client) attempt(req *http.Request, retry bool) (*http.Response, error) {
	if c.metrics == nil {
		return c.http.Do(req)
	}
	m := c.metrics
	if retry {
		m.retries.Inc()
	}
	return m.observe(req, c.http.Do)
}

func (m *clientMetrics) observe(req *http.Request, do func(*http.Request) (*http.Response, error)) (*http.Response, error) {
	m.active.Inc()
	defer m.active.Dec()
	start := time.Now()
	var requested atomic.Int64
	trace := &httptrace.ClientTrace{
		GetConn: func(string) { requested.Store(time.Now().UnixNano()) },
		GotConn: func(info httptrace.GotConnInfo) {
			if at := requested.Load(); at != 0 {
				m.connectionWait.WithLabelValues(strconv.FormatBool(info.Reused)).Observe(float64(time.Now().UnixNano()-at) / float64(time.Second))
			}
		},
	}
	resp, err := do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	outcome := "error"
	var ne net.Error
	switch {
	case err == nil:
		outcome = strconv.Itoa(resp.StatusCode)
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		outcome = "timeout"
	case errors.Is(err, context.Canceled):
		outcome = "canceled"
	}
	m.requests.WithLabelValues(outcome).Inc()
	m.latency.WithLabelValues(outcome).Observe(time.Since(start).Seconds())
	return resp, err
}

// ObserveTransport wraps a standard HTTP client's transport without changing
// redirects, timeouts, retries or pool configuration.
func ObserveTransport(transport http.RoundTripper, reg prometheus.Registerer, dependency string) http.RoundTripper {
	if transport == nil {
		transport = http.DefaultTransport
	}
	m := newClientMetrics()
	prometheus.WrapRegistererWith(prometheus.Labels{"dependency": dependency}, reg).MustRegister(m.requests, m.latency, m.active, m.connectionWait)
	return observedTransport{transport, m}
}

type observedTransport struct {
	base    http.RoundTripper
	metrics *clientMetrics
}

func (t observedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return t.metrics.observe(req, t.base.RoundTrip)
}
func (t observedTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}
