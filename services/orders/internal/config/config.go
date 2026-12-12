// Package config — конфигурация orders-service из окружения (12-factor).
package config

import (
	"errors"
	"net/url"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/config"
)

// Config — настройки сервиса.
type Config struct {
	config.Base
	Auth         authclient.Options // AUTH_MODE (dev|jwks), AUTH_JWKS_URL, AUTH_ISSUER, AUTH_AUDIENCE
	KafkaBrokers []string

	MenuURL            string        // menu-service
	AvailabilityMaxAge time.Duration // maximum age of a restaurant snapshot
	UpstreamTimeout    time.Duration // на одну попытку вызова menu

	PaymentTimeout  time.Duration // неоплаченный заказ отменяется через это время
	UnknownGrace    time.Duration // доп. срок для заказов с неизвестным итогом оплаты
	CartTTL         time.Duration // заброшенная корзина удаляется через это время
	JanitorInterval time.Duration

	PrepMinutes     int           // типовое время приготовления для ETA без свежей оценки производства
	DeliveryMinutes int           // типовое время доставки
	LeadTimeTTL     time.Duration // срок годности production.lead.time (S4)
	DeliveryEtaTTL  time.Duration // срок годности оценки вручения от курьерской системы (S7)

	NotReceivedAfter time.Duration // готовый заказ самовывоза, не выданный за это время, → not_received (S6)

	PromotionCacheTTL time.Duration // как долго расчёт скидок использует снимок реплики акций; 0 — без кэша (S8)
}

// Load читает окружение; возвращает все найденные ошибки разом.
func Load() (Config, error) {
	r := config.FromEnv()
	c := Config{
		Base:               config.LoadBase(r, "orders", "8084", true),
		KafkaBrokers:       r.List("KAFKA_BROKERS", nil),
		MenuURL:            r.String("MENU_URL", "http://localhost:8083"),
		AvailabilityMaxAge: r.Duration("RESTAURANT_AVAILABILITY_MAX_AGE", 2*time.Minute),
		UpstreamTimeout:    r.Duration("UPSTREAM_TIMEOUT", 800*time.Millisecond),
		PaymentTimeout:     r.Duration("PAYMENT_TIMEOUT", 15*time.Minute),
		UnknownGrace:       r.Duration("PAYMENT_UNKNOWN_GRACE", time.Hour),
		CartTTL:            r.Duration("CART_TTL", 7*24*time.Hour),
		JanitorInterval:    r.Duration("JANITOR_INTERVAL", 30*time.Second),
		PrepMinutes:        r.Int("ETA_PREP_MINUTES", 20),
		DeliveryMinutes:    r.Int("ETA_DELIVERY_MINUTES", 30),
		LeadTimeTTL:        r.Duration("LEAD_TIME_TTL", 15*time.Minute),
		DeliveryEtaTTL:     r.Duration("DELIVERY_ETA_TTL", 30*time.Minute),

		NotReceivedAfter: r.Duration("NOT_RECEIVED_AFTER", 2*time.Hour),

		PromotionCacheTTL: r.Duration("PROMOTION_CACHE_TTL", 2*time.Second),
	}
	err := r.Err()
	var bad []error
	if u, e := url.Parse(c.MenuURL); e != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		bad = append(bad, errors.New("MENU_URL must be an http(s) URL"))
	}
	for k, v := range map[string]time.Duration{"RESTAURANT_AVAILABILITY_MAX_AGE": c.AvailabilityMaxAge, "UPSTREAM_TIMEOUT": c.UpstreamTimeout, "PAYMENT_TIMEOUT": c.PaymentTimeout, "PAYMENT_UNKNOWN_GRACE": c.UnknownGrace,
		"CART_TTL": c.CartTTL, "JANITOR_INTERVAL": c.JanitorInterval, "LEAD_TIME_TTL": c.LeadTimeTTL, "DELIVERY_ETA_TTL": c.DeliveryEtaTTL, "NOT_RECEIVED_AFTER": c.NotReceivedAfter} {
		if v <= 0 {
			bad = append(bad, errors.New(k+" must be positive"))
		}
	}
	if c.PromotionCacheTTL < 0 {
		bad = append(bad, errors.New("PROMOTION_CACHE_TTL must be non-negative"))
	}
	if c.PrepMinutes <= 0 || c.DeliveryMinutes < 0 {
		bad = append(bad, errors.New("ETA_PREP_MINUTES must be positive, ETA_DELIVERY_MINUTES non-negative"))
	}
	c.Auth = authclient.OptionsFromEnv(r, c.Env)
	return c, errors.Join(append([]error{err}, bad...)...)
}
