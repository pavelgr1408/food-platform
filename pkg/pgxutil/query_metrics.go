package pgxutil

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
)

type queryStart struct{}
type queryMetrics struct {
	duration *prometheus.HistogramVec
}

func newQueryMetrics() *queryMetrics {
	return &queryMetrics{duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "db_query_duration_seconds", Help: "PostgreSQL query duration including result consumption.", Buckets: prometheus.DefBuckets}, []string{"result"})}
}
func (m *queryMetrics) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryStart{}, time.Now())
}
func (m *queryMetrics) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	start, ok := ctx.Value(queryStart{}).(time.Time)
	if !ok {
		return
	}
	result := "success"
	if data.Err != nil {
		result = "error"
	}
	m.duration.WithLabelValues(result).Observe(time.Since(start).Seconds())
}
