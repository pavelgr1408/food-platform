package pgxutil

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// PoolCollectors exposes pgx pool statistics without acquiring connections.
func PoolCollectors(pool *pgxpool.Pool) []prometheus.Collector {
	gauge := func(name, help string, read func(*pgxpool.Stat) int32) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 { return float64(read(pool.Stat())) })
	}
	counter := func(name, help string, read func(*pgxpool.Stat) float64) prometheus.Collector {
		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: name, Help: help}, func() float64 { return read(pool.Stat()) })
	}
	collectors := []prometheus.Collector{
		gauge("db_pool_acquired_connections", "Acquired PostgreSQL connections.", (*pgxpool.Stat).AcquiredConns),
		gauge("db_pool_idle_connections", "Idle PostgreSQL connections.", (*pgxpool.Stat).IdleConns),
		gauge("db_pool_constructing_connections", "PostgreSQL connections being established.", (*pgxpool.Stat).ConstructingConns),
		gauge("db_pool_max_connections", "PostgreSQL connection limit.", (*pgxpool.Stat).MaxConns),
		counter("db_pool_acquires_total", "Successful connection acquisitions.", func(s *pgxpool.Stat) float64 { return float64(s.AcquireCount()) }),
		counter("db_pool_canceled_acquires_total", "Canceled connection acquisitions.", func(s *pgxpool.Stat) float64 { return float64(s.CanceledAcquireCount()) }),
		counter("db_pool_empty_acquires_total", "Acquisitions that waited for a connection.", func(s *pgxpool.Stat) float64 { return float64(s.EmptyAcquireCount()) }),
		counter("db_pool_wait_seconds_total", "Time waiting for connections when pool was empty.", func(s *pgxpool.Stat) float64 { return s.EmptyAcquireWaitTime().Seconds() }),
	}
	if tracer, ok := pool.Config().ConnConfig.Tracer.(*queryMetrics); ok {
		collectors = append(collectors, tracer.duration)
	}
	return collectors
}
