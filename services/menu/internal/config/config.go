// Package config — конфигурация menu-service из окружения (12-factor).
package config

import (
	"errors"
	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/config"
	"time"
)

// Config — настройки сервиса.
type Config struct {
	config.Base
	KafkaBrokers   []string
	ReservationTTL time.Duration
	Auth           authclient.Options // AUTH_MODE (dev|jwks), AUTH_JWKS_URL, AUTH_ISSUER, AUTH_AUDIENCE
	SeedOnStart    bool               // загрузить встроенные меню при старте (dev/demo)
}

// Load читает окружение; возвращает все найденные ошибки разом.
func Load() (Config, error) {
	r := config.FromEnv()
	c := Config{
		Base:           config.LoadBase(r, "menu", "8083", true),
		KafkaBrokers:   r.List("KAFKA_BROKERS", nil),
		ReservationTTL: r.Duration("MENU_RESERVATION_TTL", 2*time.Minute),
		SeedOnStart:    r.Bool("SEED_ON_START", false),
	}
	c.Auth = authclient.OptionsFromEnv(r, c.Env)
	if c.ReservationTTL < time.Second {
		return c, errors.Join(r.Err(), errors.New("MENU_RESERVATION_TTL must be at least one second"))
	}
	return c, r.Err()
}
