package kafka

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Transport metrics use Kafka protocol API keys, never broker addresses or errors.
// A broker request may carry multiple records; these counters are request-level.
type transportMetrics struct {
	bufferedAt             sync.Map // *kgo.Record -> time.Time, removed in unbuffered hook
	ackDuration            *prometheus.HistogramVec
	partitionReadyDuration *prometheus.HistogramVec
	requests               *prometheus.CounterVec
	latency                *prometheus.HistogramVec
	throttle               prometheus.Counter
	written                *prometheus.CounterVec
	groupErrors            prometheus.Counter
	assigned               *prometheus.GaugeVec
	rebalances             prometheus.Counter
	rebalanceDuration      prometheus.Histogram
	revokedAt              time.Time
}

func newTransportMetrics() *transportMetrics {
	return &transportMetrics{
		ackDuration:            prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "kafka_producer_ack_duration_seconds", Help: "Per-record publication duration through acknowledgement or failure.", Buckets: latencyBuckets}, []string{"topic", "result"}),
		partitionReadyDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "kafka_producer_partition_ready_duration_seconds", Help: "Time from submitting a record until it is partitioned and queued for broker publication, including admission and metadata wait.", Buckets: latencyBuckets}, []string{"topic"}),
		requests:               prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_client_broker_requests_total", Help: "Broker protocol requests by transport outcome."}, []string{"api_key", "result"}),
		latency:                prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "kafka_client_broker_request_duration_seconds", Help: "Broker request round-trip duration.", Buckets: latencyBuckets}, []string{"api_key"}),
		throttle:               prometheus.NewCounter(prometheus.CounterOpts{Name: "kafka_client_throttle_seconds_total", Help: "Broker-imposed throttle time."}),
		written:                prometheus.NewCounterVec(prometheus.CounterOpts{Name: "kafka_producer_compressed_batch_bytes_total", Help: "Compressed bytes in successfully written batches."}, []string{"topic"}),
		assigned:               prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: "kafka_consumer_assigned_partitions", Help: "Partitions assigned to this consumer by topic."}, []string{"topic"}),
		rebalances:             prometheus.NewCounter(prometheus.CounterOpts{Name: "kafka_consumer_assignments_total", Help: "Group assignment callbacks including initial assignment."}),
		rebalanceDuration:      prometheus.NewHistogram(prometheus.HistogramOpts{Name: "kafka_consumer_rebalance_duration_seconds", Help: "Time from revocation callback to subsequent assignment callback.", Buckets: latencyBuckets}),
		groupErrors:            prometheus.NewCounter(prometheus.CounterOpts{Name: "kafka_consumer_group_errors_total", Help: "Errors terminating a group session."}),
	}
}
func (m *transportMetrics) register(r prometheus.Registerer, role string) {
	// Preserve producer application metric labels; transport families carry client_role.
	if role == "producer" {
		r.MustRegister(m.ackDuration, m.partitionReadyDuration)
	}
	r = prometheus.WrapRegistererWith(prometheus.Labels{"client_role": role}, r)
	r.MustRegister(m.requests, m.latency, m.throttle)
	if role == "producer" {
		r.MustRegister(m.written)
	} else {
		r.MustRegister(m.groupErrors, m.assigned, m.rebalances, m.rebalanceDuration)
	}
}
func (m *transportMetrics) OnBrokerE2E(_ kgo.BrokerMetadata, key int16, e kgo.BrokerE2E) {
	api := strconv.Itoa(int(key))
	m.requests.WithLabelValues(api, result(e.Err())).Inc()
	m.latency.WithLabelValues(api).Observe(e.DurationE2E().Seconds())
}
func (m *transportMetrics) OnBrokerThrottle(_ kgo.BrokerMetadata, d time.Duration, _ bool) {
	m.throttle.Add(d.Seconds())
}
func (m *transportMetrics) OnProduceBatchWritten(_ kgo.BrokerMetadata, topic string, _ int32, b kgo.ProduceBatchMetrics) {
	m.written.WithLabelValues(topic).Add(float64(b.CompressedBytes))
}
func (m *transportMetrics) OnGroupManageError(_ error) { m.groupErrors.Inc() }

// franz-go serializes partition callbacks. Cooperative assignment can revoke
// and add subsets, so counters are adjusted by the callback's partition count.
func (m *transportMetrics) onAssigned(_ context.Context, _ *kgo.Client, partitions map[string][]int32) {
	m.rebalances.Inc()
	for topic, ids := range partitions {
		m.assigned.WithLabelValues(topic).Add(float64(len(ids)))
	}
	if !m.revokedAt.IsZero() {
		m.rebalanceDuration.Observe(time.Since(m.revokedAt).Seconds())
		m.revokedAt = time.Time{}
	}
}
func (m *transportMetrics) onRevoked(_ context.Context, _ *kgo.Client, partitions map[string][]int32) {
	m.revokedAt = time.Now()
	for topic, ids := range partitions {
		m.assigned.WithLabelValues(topic).Sub(float64(len(ids)))
	}
}

// These hooks observe each record without replacing ProduceSync or changing its
// callback order, cancellation, buffering, retries, or acknowledgement policy.
func (m *transportMetrics) OnProduceRecordBuffered(r *kgo.Record) { m.bufferedAt.Store(r, time.Now()) }
func (m *transportMetrics) OnProduceRecordPartitioned(r *kgo.Record, _ int32) {
	if start, ok := m.bufferedAt.Load(r); ok {
		m.partitionReadyDuration.WithLabelValues(r.Topic).Observe(time.Since(start.(time.Time)).Seconds())
	}
}
func (m *transportMetrics) OnProduceRecordUnbuffered(r *kgo.Record, err error) {
	if start, ok := m.bufferedAt.LoadAndDelete(r); ok {
		m.ackDuration.WithLabelValues(r.Topic, result(err)).Observe(time.Since(start.(time.Time)).Seconds())
	}
}
