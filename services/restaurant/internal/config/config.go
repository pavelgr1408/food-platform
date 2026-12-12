// Package config — конфигурация restaurant-service из окружения (12-factor).
package config

import (
	"errors"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/config"
)

// Config — настройки сервиса.
type Config struct {
	config.Base
	Auth                        authclient.Options // AUTH_MODE (dev|jwks), AUTH_JWKS_URL, AUTH_ISSUER, AUTH_AUDIENCE
	KafkaBrokers                []string
	AvailabilityRefreshInterval time.Duration
	SeedOnStart                 bool // загрузить встроенный справочник ресторанов при старте (dev/demo)
}

// Load читает окружение; возвращает все найденные ошибки разом.
func Load() (Config, error) {
	r := config.FromEnv()
	c := Config{
		Base:                        config.LoadBase(r, "restaurant", "8082", true),
		SeedOnStart:                 r.Bool("SEED_ON_START", false),
		KafkaBrokers:                r.List("KAFKA_BROKERS", nil),
		AvailabilityRefreshInterval: r.Duration("AVAILABILITY_REFRESH_INTERVAL", 30*time.Second),
	}
	c.Auth = authclient.OptionsFromEnv(r, c.Env)
	if c.AvailabilityRefreshInterval <= 0 {
		return c, errors.Join(r.Err(), errors.New("AVAILABILITY_REFRESH_INTERVAL must be positive"))
	}
	return c, r.Err()
}
