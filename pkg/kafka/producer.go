package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Producer — синхронный продюсер (acks=all, идемпотентная запись franz-go по умолчанию).
type Producer struct {
	cl        *kgo.Client
	clientID  string
	metrics   *producerMetrics
	transport *transportMetrics
}

// NewProducer подключается к брокерам. clientID — для диагностики на брокере.
func NewProducer(brokers []string, clientID string, opts ...kgo.Opt) (*Producer, error) {
	transport := newTransportMetrics()
	base := []kgo.Opt{kgo.WithHooks(transport), kgo.SeedBrokers(brokers...), kgo.ClientID(clientID), kgo.RequiredAcks(kgo.AllISRAcks())}
	cl, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("kafka producer: %w", err)
	}
	return &Producer{cl: cl, clientID: clientID, transport: transport}, nil
}

// Publish отправляет события и ждёт подтверждения всех; порядок записей с одним ключом сохраняется.
func (p *Producer) Publish(ctx context.Context, evs ...Event) error {
	if len(evs) == 0 {
		return nil
	}
	recs := make([]*kgo.Record, len(evs))
	for i, e := range evs {
		recs[i] = e.record()
	}
	if p.metrics == nil {
		return p.cl.ProduceSync(ctx, recs...).FirstErr()
	}
	for _, rec := range recs {
		p.metrics.attempts.WithLabelValues(rec.Topic).Inc()
	}
	start := time.Now()
	p.metrics.pending.Add(float64(len(recs)))
	defer p.metrics.pending.Sub(float64(len(recs)))
	results := p.cl.ProduceSync(ctx, recs...)
	elapsed := time.Since(start).Seconds()
	for _, res := range results {
		outcome := result(res.Err)
		p.metrics.records.WithLabelValues(res.Record.Topic, outcome).Inc()
		p.metrics.latency.WithLabelValues(res.Record.Topic, outcome).Observe(elapsed)
		if res.Err == nil {
			p.metrics.bytes.WithLabelValues(res.Record.Topic).Add(float64(len(res.Record.Value)))
		}
	}
	return results.FirstErr()
}

// Ping — проверка связи с брокером для readiness.
func (p *Producer) Ping(ctx context.Context) error { return p.cl.Ping(ctx) }

// Close закрывает клиента.
func (p *Producer) Close() { p.cl.Close() }
