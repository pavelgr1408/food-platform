package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"
)

// ConsumerConfig — настройки идемпотентного консьюмера.
type ConsumerConfig struct {
	Brokers     []string
	Group       string // имя consumer group; оно же имя inbox-консьюмера
	Topics      []string
	Pool        *pgxpool.Pool
	Handler     TxHandler
	DLQ         Publisher     // куда писать «ядовитые»; по умолчанию — свой продюсер
	MaxAttempts int           // попыток обработки до DLQ, по умолчанию 5
	Backoff     time.Duration // базовая пауза между попытками, по умолчанию 200ms
	MaxBackoff  time.Duration // потолок, по умолчанию 5s
	Log         *slog.Logger
	Opts        []kgo.Opt // дополнительные опции franz-go (тесты, TLS/SASL)
}

// Consumer читает топики группой, обрабатывает записи последовательно в пределах
// партиции через inbox и коммитит оффсет только после успеха (или после записи в DLQ).
type Consumer struct {
	cfg       ConsumerConfig
	cl        *kgo.Client
	metrics   *consumerMetrics
	transport *transportMetrics
	own       *Producer // создан нами для DLQ
}

// NewConsumer создаёт консьюмера. Автокоммит выключен.
func NewConsumer(cfg ConsumerConfig) (*Consumer, error) {
	if cfg.Group == "" || len(cfg.Topics) == 0 || cfg.Pool == nil || cfg.Handler == nil {
		return nil, errors.New("kafka consumer: Group, Topics, Pool and Handler are required")
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 5
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = 200 * time.Millisecond
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 5 * time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	transport := newTransportMetrics()
	opts := append([]kgo.Opt{kgo.WithHooks(transport),
		kgo.SeedBrokers(cfg.Brokers...), kgo.ClientID(cfg.Group),
		kgo.ConsumerGroup(cfg.Group), kgo.ConsumeTopics(cfg.Topics...),
		kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsAssigned(transport.onAssigned), kgo.OnPartitionsRevoked(transport.onRevoked),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
	}, cfg.Opts...)
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka consumer: %w", err)
	}
	c := &Consumer{cfg: cfg, cl: cl, transport: transport}
	if cfg.DLQ == nil {
		p, err := NewProducer(cfg.Brokers, cfg.Group+"-dlq", cfg.Opts...)
		if err != nil {
			cl.Close()
			return nil, err
		}
		c.own, c.cfg.DLQ = p, p
	}
	return c, nil
}

// Run блокируется до отмены ctx.
func (c *Consumer) Run(ctx context.Context) error {
	if c.metrics != nil {
		c.metrics.active.Set(1)
		defer c.metrics.active.Set(0)
		defer c.metrics.polled.Reset()
	}
	for {
		fetches := c.cl.PollFetches(ctx)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return ctx.Err()
		}
		fetches.EachError(func(t string, p int32, err error) {
			c.count(t, "fetch_error")
			c.cfg.Log.ErrorContext(ctx, "kafka fetch error", "topic", t, "partition", p, "error", err)
		})
		fetches.EachRecord(func(r *kgo.Record) {
			c.count(r.Topic, "received")
			if c.metrics != nil {
				c.metrics.polled.WithLabelValues(r.Topic).Inc()
			}
		})
		var failed error
		fetches.EachRecord(func(r *kgo.Record) {
			if failed != nil {
				return
			}
			if c.metrics != nil {
				c.metrics.inflight.WithLabelValues(r.Topic).Inc()
				if !r.Timestamp.IsZero() {
					c.metrics.age.WithLabelValues(r.Topic).Observe(max(0, time.Since(r.Timestamp).Seconds()))
				}
			}
			start := time.Now()
			err := c.handle(ctx, r)
			if c.metrics != nil {
				c.metrics.duration.WithLabelValues(r.Topic).Observe(time.Since(start).Seconds())
			}
			if err != nil {
				if c.metrics != nil {
					c.metrics.inflight.WithLabelValues(r.Topic).Dec()
				}
				failed = err
				return
			}
			start = time.Now()
			err = c.cl.CommitRecords(ctx, r)
			if c.metrics != nil {
				c.metrics.commit.WithLabelValues(r.Topic, result(err)).Observe(time.Since(start).Seconds())
				c.metrics.polled.WithLabelValues(r.Topic).Dec()
				c.metrics.inflight.WithLabelValues(r.Topic).Dec()
			}
			if err != nil {
				c.count(r.Topic, "commit_error")
				c.cfg.Log.ErrorContext(ctx, "kafka commit failed", "error", err)
			}
		})
		c.cl.AllowRebalance()
		if failed != nil {
			return failed // отмена контекста во время обработки
		}
	}
}

// handle: до MaxAttempts попыток → DLQ. Возвращает ошибку только при отмене ctx.
func (c *Consumer) handle(ctx context.Context, r *kgo.Record) error {
	ev, err := decode(r)
	if err != nil {
		c.count(r.Topic, "decode_error")
		return c.dead(ctx, r, ev, err, 0)
	}
	var last error
	backoff := c.cfg.Backoff
	for attempt := 1; attempt <= c.cfg.MaxAttempts; attempt++ {
		if attempt > 1 {
			c.count(r.Topic, "retry")
		}
		processed, err := processOnce(ctx, c.cfg.Pool, c.cfg.Group, ev, c.cfg.Handler, func(outcome string) { c.count(r.Topic, outcome) })
		if err == nil {
			if processed {
				c.count(r.Topic, "success")
				c.processed(ev)
			} else {
				c.count(r.Topic, "duplicate")
				c.cfg.Log.DebugContext(ctx, "duplicate event skipped", "event_id", ev.ID, "topic", r.Topic)
			}
			return nil
		}
		c.count(r.Topic, "processing_error")
		last = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.cfg.Log.WarnContext(ev.Context(ctx), "event handling failed", "event_id", ev.ID, "topic", r.Topic, "attempt", attempt, "error", err)
		if attempt < c.cfg.MaxAttempts {
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return ctx.Err()
			}
			if backoff *= 2; backoff > c.cfg.MaxBackoff {
				backoff = c.cfg.MaxBackoff
			}
		}
	}
	return c.dead(ctx, r, ev, last, c.cfg.MaxAttempts)
}

// dead публикует запись в <topic>.dlq и возвращает nil (запись «закрыта»).
// Если DLQ недоступен — повторяем, пока жив ctx: терять сообщение хуже, чем ждать.
func (c *Consumer) dead(ctx context.Context, r *kgo.Record, ev Event, cause error, attempts int) error {
	if ev.ID.String() == "00000000-0000-0000-0000-000000000000" {
		ev.ID = newID()
	}
	ev.Topic = r.Topic + DLQSuffix
	ev.Key = string(r.Key)
	if ev.Key == "" {
		ev.Key = "unkeyed"
	}
	ev.Extra = map[string]string{
		HeaderDLQError:    cause.Error(),
		HeaderDLQSource:   fmt.Sprintf("%s/%d@%d", r.Topic, r.Partition, r.Offset),
		HeaderDLQAttempts: strconv.Itoa(attempts),
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}
	backoff := c.cfg.Backoff
	for {
		if err := c.cfg.DLQ.Publish(ctx, ev); err == nil {
			c.count(r.Topic, "dlq")
			c.cfg.Log.ErrorContext(ctx, "event moved to DLQ", "topic", ev.Topic, "source", ev.Extra[HeaderDLQSource], "cause", cause.Error())
			return nil
		} else if ctx.Err() != nil {
			return ctx.Err()
		} else {
			c.count(r.Topic, "dlq_error")
			c.cfg.Log.ErrorContext(ctx, "DLQ publish failed", "error", err)
		}
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return ctx.Err()
		}
		if backoff *= 2; backoff > c.cfg.MaxBackoff {
			backoff = c.cfg.MaxBackoff
		}
	}
}

// Close останавливает консьюмера (и собственный DLQ-продюсер).
func (c *Consumer) Close() {
	c.cl.Close()
	if c.own != nil {
		c.own.Close()
	}
}
