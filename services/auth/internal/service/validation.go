package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/pavelgr1408/food-platform/pkg/metrics"
	"github.com/pavelgr1408/food-platform/pkg/redisx"
	"github.com/pavelgr1408/food-platform/services/auth/internal/domain"
	"github.com/pavelgr1408/food-platform/services/auth/internal/store"
	"github.com/pavelgr1408/food-platform/services/auth/internal/token"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	epochLease    = 500 * time.Millisecond // Must be shorter than the DB write barrier.
	epochRefresh  = 125 * time.Millisecond
	fillLockTTL   = 400 * time.Millisecond
	validationTTL = 650 * time.Millisecond
)

var errValidationBusy = errors.New("auth validation capacity exhausted")

type validationLease struct {
	epoch   uuid.UUID
	started time.Time
	dbTime  time.Time
}

func (l *validationLease) valid() bool {
	// Check both clocks so a suspended process cannot keep using an old lease.
	now := time.Now()
	return l != nil && now.Sub(l.started) < epochLease &&
		now.UnixNano()-l.started.UnixNano() < int64(epochLease) &&
		now.UnixNano() >= l.started.UnixNano()
}

type validator struct {
	store      *store.Postgres
	cache      *redisx.Client
	redisLimit chan struct{}
	dbLimit    chan struct{}
	dbTimeout  time.Duration
	redisTime  time.Duration
	lease      atomic.Pointer[validationLease]
	cacheCount *prometheus.CounterVec
	redisOp    *prometheus.HistogramVec
	dbCount    *prometheus.CounterVec
	latency    prometheus.Histogram
}

func (s *Service) ConfigureValidation(ctx context.Context, cache *redisx.Client, reg *metrics.Registry, redisTime, dbTimeout time.Duration, dbConcurrency int) {
	v := &validator{
		store: s.store, cache: cache, dbTimeout: dbTimeout, redisTime: redisTime,
		redisLimit: make(chan struct{}, 32), dbLimit: make(chan struct{}, dbConcurrency),
		cacheCount: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "auth_validation_cache_total", Help: "Access token cache lookups by outcome."}, []string{"result"}),
		redisOp:    prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "auth_validation_redis_seconds", Help: "Redis operations for access token validation.", Buckets: prometheus.ExponentialBuckets(.0001, 2, 12)}, []string{"operation", "result"}),
		dbCount:    prometheus.NewCounterVec(prometheus.CounterOpts{Name: "auth_validation_postgres_total", Help: "PostgreSQL validation queries and admission failures by reason."}, []string{"reason"}),
		latency:    prometheus.NewHistogram(prometheus.HistogramOpts{Name: "auth_validation_seconds", Help: "Online access token validation latency.", Buckets: prometheus.ExponentialBuckets(.0001, 2, 15)}),
	}
	s.validation = v
	reg.MustRegister("auth", v.cacheCount, v.redisOp, v.dbCount, v.latency)
	if cache != nil {
		go v.refreshEpoch(ctx)
	}
}

func (v *validator) refreshEpoch(ctx context.Context) {
	ticker := time.NewTicker(epochRefresh)
	defer ticker.Stop()
	for ctx.Err() == nil {
		started := time.Now()
		queryCtx, cancel := context.WithTimeout(ctx, v.dbTimeout)
		v.dbCount.WithLabelValues("epoch").Inc()
		epoch, dbTime, err := v.store.ValidationEpoch(queryCtx)
		cancel()
		if err == nil {
			v.lease.Store(&validationLease{epoch, started, dbTime})
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Validation snapshots contain exactly the fields required by the HTTP contract
// and permission checks. Password hashes and bearer material never enter Redis.
type cachedUser struct {
	Phone       string            `json:"phone"`
	Roles       []domain.UserRole `json:"roles"`
	Restaurants []uuid.UUID       `json:"restaurants"`
}

func (v *validator) user(ctx context.Context, raw string, claims *token.AccessClaims) (domain.User, error) {
	ctx, cancel := context.WithTimeout(ctx, validationTTL)
	defer cancel()
	id := uuid.MustParse(claims.Subject)
	expires := claims.ExpiresAt.Time
	if v.cache == nil {
		return v.fromDB(ctx, id, expires, "disabled", "", nil)
	}
	lease := v.lease.Load()
	if !lease.valid() {
		v.cacheCount.WithLabelValues("epoch_unavailable").Inc()
		return v.fromDB(ctx, id, expires, "epoch_unavailable", "", nil)
	}
	key := cacheKey(lease.epoch, raw)
	owner := uuid.NewString()
	miss := false
	for {
		u, err := v.cached(ctx, id, key, expires, lease)
		switch {
		case err == nil:
			result := "hit"
			if miss {
				result = "coalesced"
			}
			v.cacheCount.WithLabelValues(result).Inc()
			return u, nil
		case errors.Is(err, domain.ErrInvalidAccessToken):
			return domain.User{}, err
		case !errors.Is(err, redisx.ErrNil):
			v.cacheCount.WithLabelValues("error").Inc()
			return v.fromDB(ctx, id, expires, "redis_error", "", nil)
		}
		if !miss {
			v.cacheCount.WithLabelValues("miss").Inc()
			miss = true
		}

		var acquired bool
		err = v.redis(ctx, "acquire", func(ctx context.Context) (err error) {
			acquired, err = v.cache.Acquire(ctx, key+":fill", owner, fillLockTTL)
			return err
		})
		if err != nil {
			return v.fromDB(ctx, id, expires, "redis_error", "", nil)
		}
		if acquired {
			// A filler can have completed between GET and acquiring the key.
			u, err := v.cached(ctx, id, key, expires, lease)
			if errors.Is(err, redisx.ErrNil) {
				u, err = v.fromDB(ctx, id, expires, "miss", key, lease)
			} else if err != nil && !errors.Is(err, domain.ErrInvalidAccessToken) {
				u, err = v.fromDB(ctx, id, expires, "redis_error", "", nil)
			}
			_ = v.redis(ctx, "release", func(ctx context.Context) error {
				return v.cache.Release(ctx, key+":fill", owner)
			})
			if err == nil && !beforeExpiration(expires, lease.dbTime, lease.started) {
				return domain.User{}, domain.ErrInvalidAccessToken
			}
			return u, err
		}

		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return domain.User{}, ctx.Err()
		case <-timer.C:
		}
		if !lease.valid() {
			return v.fromDB(ctx, id, expires, "epoch_unavailable", "", nil)
		}
	}
}

func (v *validator) cached(ctx context.Context, id uuid.UUID, key string, expires time.Time, lease *validationLease) (domain.User, error) {
	var data string
	err := v.redis(ctx, "get", func(ctx context.Context) (err error) {
		data, err = v.cache.Get(ctx, key)
		return err
	})
	if err != nil {
		return domain.User{}, err
	}
	var u cachedUser
	if json.Unmarshal([]byte(data), &u) != nil || u.Phone == "" || !lease.valid() {
		return domain.User{}, errors.New("unusable cached authorization snapshot")
	}
	if !beforeExpiration(expires, lease.dbTime, lease.started) {
		return domain.User{}, domain.ErrInvalidAccessToken
	}
	return domain.User{ID: id, Phone: u.Phone, Status: domain.StatusActive, Roles: u.Roles, Restaurants: u.Restaurants}, nil
}

func (v *validator) fromDB(ctx context.Context, id uuid.UUID, expires time.Time, reason, key string, lease *validationLease) (domain.User, error) {
	select {
	case v.dbLimit <- struct{}{}:
	default:
		v.dbCount.WithLabelValues("saturated").Inc()
		return domain.User{}, errValidationBusy
	}
	started := time.Now()
	queryCtx, cancel := context.WithTimeout(ctx, v.dbTimeout)
	v.dbCount.WithLabelValues(reason).Inc()
	u, epoch, dbTime, err := v.store.ValidationUser(queryCtx, id)
	cancel()
	<-v.dbLimit
	if err != nil {
		return domain.User{}, err
	}
	if !beforeExpiration(expires, dbTime, started) {
		return domain.User{}, domain.ErrInvalidAccessToken
	}
	if lease != nil && lease.epoch == epoch && lease.valid() && u.Active() {
		value, err := json.Marshal(cachedUser{u.Phone, u.Roles, u.Restaurants})
		if err == nil {
			_ = v.redis(ctx, "set", func(ctx context.Context) error {
				return v.cache.SetUntil(ctx, key, string(value), expires)
			})
		}
	}
	if !beforeExpiration(expires, dbTime, started) {
		return domain.User{}, domain.ErrInvalidAccessToken
	}
	return u, nil
}

func (v *validator) redis(ctx context.Context, name string, run func(context.Context) error) error {
	started := time.Now()
	err := errValidationBusy
	select {
	case v.redisLimit <- struct{}{}:
		commandCtx, cancel := context.WithTimeout(ctx, v.redisTime)
		err = run(commandCtx)
		cancel()
		<-v.redisLimit
	default:
	}
	result := "ok"
	if err != nil && !errors.Is(err, redisx.ErrNil) {
		result = "error"
	}
	v.redisOp.WithLabelValues(name, result).Observe(time.Since(started).Seconds())
	return err
}

func cacheKey(epoch uuid.UUID, raw string) string {
	hash := sha256.Sum256([]byte(raw))
	return "auth:access:v1:" + epoch.String() + ":" + hex.EncodeToString(hash[:])
}

func beforeExpiration(expires, dbTime, started time.Time) bool {
	// The DB timestamp was obtained during the query. Adding the whole elapsed
	// interval errs on the side of expiring the token early.
	return time.Now().Before(expires) && dbTime.Add(time.Since(started)).Before(expires)
}
