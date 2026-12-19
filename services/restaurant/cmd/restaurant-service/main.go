// restaurant-service: каталог (UC-FND-01) и источник снимков доступности.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // IANA-зоны в бинаре: distroless-образ не содержит /usr/share/zoneinfo

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/logging"
	"github.com/pavelgr1408/food-platform/pkg/metrics"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/config"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/httpapi"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/seed"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/service"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/store"
	"github.com/pavelgr1408/food-platform/services/restaurant/migrations"
)

func main() {
	cfg, err := config.Load()
	log := logging.New(logging.Options{Service: "restaurant", Env: cfg.Env, Level: cfg.LogLevel})
	if err != nil {
		log.Error("configuration error", "error", err)
		os.Exit(1)
	}
	if err := run(cfg, log); err != nil {
		log.Error("service stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(cfg config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxutil.Open(ctx, cfg.DatabaseURL, pgxutil.Options{AppName: "restaurant-service"})
	if err != nil {
		return err
	}
	defer pool.Close()

	// Миграции. В k8s — отдельной Job: `--migrate-only`.
	if err := pgxutil.Migrate(ctx, pool, log, pgxutil.Source{Module: "restaurant", FS: migrations.FS}, kafka.Migrations()); err != nil {
		return err
	}
	if pgxutil.MigrateOnly(os.Args[1:]) {
		log.Info("migrations applied, exiting (--migrate-only)")
		return nil
	}

	st := store.New(pool)
	if cfg.SeedOnStart {
		rs, err := seed.Restaurants()
		if err != nil {
			return err
		}
		if err := st.Upsert(ctx, rs); err != nil {
			return err
		}
		log.Info("seed applied", "restaurants", len(rs))
	}

	reg := metrics.New("restaurant")
	reg.MustRegister("restaurant", pgxutil.PoolCollectors(pool)...)
	if cfg.Auth.Mode == "jwks" {
		cfg.Auth.HTTP = &http.Client{Timeout: 3 * time.Second, Transport: httpx.ObserveTransport(nil, reg.Registerer, "auth-jwks")}
	}
	auth, err := authclient.New(cfg.Auth, log)
	if err != nil {
		return err
	}

	checks := []httpx.Check{{Name: "db", Fn: pgxutil.Ping(pool)}}

	var wg sync.WaitGroup
	if len(cfg.KafkaBrokers) > 0 {
		producer, err := kafka.NewProducer(cfg.KafkaBrokers, "restaurant-service")
		if err != nil {
			return err
		}
		producer.RegisterMetrics(reg.Registerer)
		defer producer.Close()
		reg.MustRegister("restaurant", kafka.OutboxCollectors(pool)...)
		relay := &kafka.Relay{Pool: pool, Pub: producer, Log: log}
		relay.RegisterMetrics(reg.Registerer)
		wg.Add(2)
		go func() { defer wg.Done(); _ = relay.Run(ctx) }()
		go func() {
			defer wg.Done()
			runAvailabilityRefresh(ctx, st, cfg.AvailabilityRefreshInterval, log)
		}()
	} else {
		log.Warn("KAFKA_BROKERS is empty: restaurant availability is not published")
	}

	handler := httpapi.New(httpapi.Deps{Log: log, Metrics: reg, Auth: auth, Checks: checks, Catalog: service.New(st)})
	srv := httpx.NewServer(":"+cfg.HTTPPort, handler)
	err = httpx.Run(ctx, srv, log, 10*time.Second)
	stop()
	wg.Wait()
	return err
}

// Refresh runs independently of the HTTP listener. The source clock throttles refreshes
// across replicas, while the shorter polling interval avoids missing the next deadline.
func runAvailabilityRefresh(ctx context.Context, st *store.Store, interval time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(max(interval/2, time.Millisecond))
	defer ticker.Stop()
	for {
		if err := st.RefreshAvailability(ctx, interval); err != nil && ctx.Err() == nil {
			log.ErrorContext(ctx, "restaurant availability refresh failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
