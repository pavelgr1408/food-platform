package httpx

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type clientMetrics struct {
	requests *prometheus.CounterVec
	retries  prometheus.Counter
	opened   prometheus.Counter
	events   *prometheus.GaugeVec
	inflight prometheus.Gauge
	latency  prometheus.Histogram
}

func newClientMetrics(cfg ClientConfig) clientMetrics {
	labels := prometheus.Labels{"integration": cfg.Integration}
	return clientMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "outbound_http_attempts_total", Help: "Outbound HTTP outcomes, including admissions rejected before contacting downstream.", ConstLabels: labels}, []string{"result"}),
		retries:  prometheus.NewCounter(prometheus.CounterOpts{Name: "outbound_http_retries_total", Help: "Outbound HTTP retries actually started.", ConstLabels: labels}),
		opened:   prometheus.NewCounter(prometheus.CounterOpts{Name: "circuit_breaker_open_transitions_total", Help: "Transitions into OPEN including failed half-open probes.", ConstLabels: labels}),
		events:   prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "circuit_breaker_open_event_timestamp_seconds", Help: "Time of the latest OPEN transition in each second of a bounded ring.", ConstLabels: labels}, []string{"slot"}),
		inflight: prometheus.NewGauge(prometheus.GaugeOpts{Name: "outbound_http_in_flight", Help: "Outbound HTTP requests holding an admission slot.", ConstLabels: labels}),
		latency:  prometheus.NewHistogram(prometheus.HistogramOpts{Name: "outbound_http_attempt_seconds", Help: "Outbound HTTP latency through response headers.", ConstLabels: labels}),
	}
}

func (c *Client) registerMetrics() {
	if c.cfg.Registry == nil {
		return
	}
	labels := prometheus.Labels{"integration": c.cfg.Integration}
	c.cfg.Registry.MustRegister(c.m.requests, c.m.retries, c.m.opened, c.m.events, c.m.inflight, c.m.latency,
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "outbound_http_limit", Help: "Outbound HTTP admission limit.", ConstLabels: labels}, func() float64 { return float64(cap(c.pool)) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "circuit_breaker_state", Help: "Outbound breaker state (0=CLOSED, 1=OPEN, 2=HALF_OPEN).", ConstLabels: labels}, func() float64 {
			switch c.br.state() {
			case "open":
				return 1
			case "half_open":
				return 2
			default:
				return 0
			}
		}),
	)
}

func (m clientMetrics) recordOpen(at time.Time) {
	m.opened.Inc()
	slot := strconv.FormatInt(at.Unix()%301, 10)
	m.events.WithLabelValues(slot).Set(float64(at.UnixMilli()) / 1000)
}
