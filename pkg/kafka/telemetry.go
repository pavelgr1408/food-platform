package kafka

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kgo"
)

var latencyBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 300}

func result(err error) string {
	if err == nil {
		return "success"
	}
	var timeout net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return "timeout"
	}
	return "error"
}

type producerMetrics struct {
	records  *prometheus.CounterVec
	attempts *prometheus.CounterVec
	bytes    *prometheus.CounterVec
	latency  *prometheus.HistogramVec
	pending  prometheus.Gauge
}

// RegisterMetrics registers a producer under its stable configured client ID.
func (p *Producer) RegisterMetrics(reg prometheus.Registerer) {
	r := prometheus.WrapRegistererWith(prometheus.Labels{"client": p.clientID}, reg)
	m := &producerMetrics{
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_producer_publish_attempts_total", Help: "Records submitted for publication."}, []string{"topic"}),
		records:  prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_producer_records_total", Help: "Record publication outcomes after ProduceSync."}, []string{"topic", "result"}),
		bytes:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_producer_payload_bytes_total", Help: "Acknowledged record value bytes."}, []string{"topic"}),
		latency:  prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "kafka_producer_ack_duration_seconds", Help: "Elapsed publication time including broker acknowledgement.", Buckets: latencyBuckets}, []string{"topic", "result"}),
		pending:  prometheus.NewGauge(prometheus.GaugeOpts{Name: "kafka_producer_pending_records", Help: "Records awaiting publication result."}),
	}
	r.MustRegister(m.attempts, m.records, m.bytes, m.latency, m.pending,
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "kafka_producer_buffered_records", Help: "Records buffered by Kafka client."}, func() float64 { return float64(p.cl.BufferedProduceRecords()) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "kafka_producer_buffered_bytes", Help: "Bytes buffered by Kafka client."}, func() float64 { return float64(p.cl.BufferedProduceBytes()) }),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "kafka_producer_buffer_record_limit", Help: "Configured record buffer capacity."}, func() float64 { return float64(p.cl.OptValue(kgo.MaxBufferedRecords).(int64)) }))
	p.transport.register(r, "producer")
	p.metrics = m
}

type consumerMetrics struct {
	events                          *prometheus.CounterVec
	duration, age, endToEnd, commit *prometheus.HistogramVec
	inflight                        *prometheus.GaugeVec
	last                            *prometheus.GaugeVec
	polled                          *prometheus.GaugeVec
	active                          prometheus.Gauge
}

// RegisterMetrics must be called before Run. Each group has a fixed label.
func (c *Consumer) RegisterMetrics(reg prometheus.Registerer) {
	r := prometheus.WrapRegistererWith(prometheus.Labels{"consumer_group": c.cfg.Group}, reg)
	hist := func(name, help string, labels ...string) *prometheus.HistogramVec {
		return prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: name, Help: help, Buckets: latencyBuckets}, labels)
	}
	m := &consumerMetrics{
		events:   prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_consumer_events_total", Help: "Consumer lifecycle outcomes, including retries and duplicates."}, []string{"topic", "outcome"}),
		duration: hist("kafka_consumer_processing_duration_seconds", "Duration of processing including application retries.", "topic"),
		age:      hist("kafka_consumer_message_age_seconds", "Age of Kafka record at processing start.", "topic"),
		endToEnd: hist("kafka_consumer_event_duration_seconds", "Elapsed event creation to successful new business processing.", "topic"),
		commit:   hist("kafka_consumer_commit_duration_seconds", "Offset commit duration.", "topic", "result"),
		polled:   prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "kafka_consumer_polled_pending_records", Help: "Polled records pending completion of processing and commit attempt."}, []string{"topic"}),
		inflight: prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "kafka_consumer_in_flight_records", Help: "Records currently being processed or committed."}, []string{"topic"}),
		last:     prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "kafka_consumer_last_success_timestamp_seconds", Help: "Unix time of last successful new business processing."}, []string{"topic"}),
		active:   prometheus.NewGauge(prometheus.GaugeOpts{Name: "kafka_consumer_active", Help: "Consumer Run loop is active."}),
	}
	r.MustRegister(m.events, m.duration, m.age, m.endToEnd, m.commit, m.polled, m.inflight, m.last, m.active,
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "kafka_consumer_buffered_records", Help: "Fetched records buffered in Kafka client."}, func() float64 { return float64(c.cl.BufferedFetchRecords()) }))
	for _, topic := range c.cfg.Topics {
		m.inflight.WithLabelValues(topic)
		m.polled.WithLabelValues(topic)
		m.last.WithLabelValues(topic)
		for _, outcome := range []string{"received", "success", "duplicate", "processing_error", "inbox_error", "handler_error", "decode_error", "retry", "dlq", "fetch_error", "commit_error", "dlq_error"} {
			m.events.WithLabelValues(topic, outcome)
		}
	}
	c.transport.register(prometheus.WrapRegistererWith(prometheus.Labels{"client": c.cfg.Group}, reg), "consumer")
	c.metrics = m
	if c.own != nil {
		c.own.RegisterMetrics(reg)
	}
}

func (c *Consumer) count(topic, outcome string) {
	if c.metrics != nil {
		c.metrics.events.WithLabelValues(topic, outcome).Inc()
	}
}
func (c *Consumer) processed(ev Event) {
	if c.metrics != nil {
		c.metrics.last.WithLabelValues(ev.Topic).SetToCurrentTime()
		if !ev.OccurredAt.IsZero() {
			c.metrics.endToEnd.WithLabelValues(ev.Topic).Observe(max(0, time.Since(ev.OccurredAt).Seconds()))
		}
	}
}

// RegisterMetrics records relay flush success and failure including DB commit.
func (r *Relay) RegisterMetrics(reg prometheus.Registerer) {
	r.flushMetrics = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "outbox_flush_duration_seconds", Help: "Outbox flush duration including publication and transaction commit.", Buckets: latencyBuckets}, []string{"result"})
	reg.MustRegister(r.flushMetrics)
}
