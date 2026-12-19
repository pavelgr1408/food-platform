// menu-service: каталог, Kafka-снимки и пакетный резерв перед оплатой.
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

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/logging"
	"github.com/pavelgr1408/food-platform/pkg/metrics"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/services/menu/internal/config"
	"github.com/pavelgr1408/food-platform/services/menu/internal/httpapi"
	"github.com/pavelgr1408/food-platform/services/menu/internal/seed"
	"github.com/pavelgr1408/food-platform/services/menu/internal/service"
	"github.com/pavelgr1408/food-platform/services/menu/internal/store"
	"github.com/pavelgr1408/food-platform/services/menu/migrations"
)

func main() {
	cfg, err := config.Load()
	log := logging.New(logging.Options{Service: "menu", Env: cfg.Env, Level: cfg.LogLevel})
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

	pool, err := pgxutil.Open(ctx, cfg.DatabaseURL, pgxutil.Options{AppName: "menu-service"})
	if err != nil {
		return err
	}
	defer pool.Close()

	// Миграции. В k8s — отдельной Job: `--migrate-only`.
	if err := pgxutil.Migrate(ctx, pool, log, pgxutil.Source{Module: "menu", FS: migrations.FS}, kafka.Migrations()); err != nil {
		return err
	}
	if pgxutil.MigrateOnly(os.Args[1:]) {
		log.Info("migrations applied, exiting (--migrate-only)")
		return nil
	}

	st := store.New(pool)
	if cfg.SeedOnStart {
		ms, err := seed.Menus()
		if err != nil {
			return err
		}
		if err := st.Upsert(ctx, ms); err != nil {
			return err
		}
		log.Info("seed applied", "menus", len(ms))
	}

	reg := metrics.New("menu")
	reg.MustRegister("menu", pgxutil.PoolCollectors(pool)...)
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
		producer, err := kafka.NewProducer(cfg.KafkaBrokers, "menu-service")
		if err != nil {
			return err
		}
		producer.RegisterMetrics(reg.Registerer)
		defer producer.Close()
		reg.MustRegister("menu", kafka.OutboxCollectors(pool)...)
		checks = append(checks, httpx.Check{Name: "kafka", Fn: producer.Ping})
		relay := &kafka.Relay{Pool: pool, Pub: producer, Log: log, PreserveKeyOrder: true}
		relay.RegisterMetrics(reg.Registerer)
		wg.Add(1)
		go func() { defer wg.Done(); _ = relay.Run(ctx) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); st.RunMaintenance(ctx, log, len(cfg.KafkaBrokers) > 0) }()
	defer func() { stop(); wg.Wait() }()

	handler := httpapi.New(httpapi.Deps{Log: log, Metrics: reg, Auth: auth, Checks: checks, Catalog: service.New(st), Reservations: st, ReservationTTL: cfg.ReservationTTL})
	srv := httpx.NewServer(":"+cfg.HTTPPort, handler)
	return httpx.Run(ctx, srv, log, 10*time.Second)
}
