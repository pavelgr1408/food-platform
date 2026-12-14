package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pavelgr1408/food-platform/services/auth/internal/domain"
	"github.com/pavelgr1408/food-platform/services/auth/internal/store"
	"github.com/pavelgr1408/food-platform/services/auth/internal/token"
	"golang.org/x/crypto/bcrypt"
)

// DefaultBcryptCost — стоимость bcrypt в проде (тесты понижают, чтобы не ждать).
const DefaultBcryptCost = 12

type Service struct {
	store      *store.Postgres
	tokens     *token.Manager
	refreshTTL time.Duration
	bcryptCost int
	now        func() time.Time
	validation *validator
}
type TokenPair struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	TokenType    string `json:"tokenType"`
	ExpiresIn    int64  `json:"expiresIn"`
}

func New(st *store.Postgres, tokens *token.Manager, refreshTTL time.Duration, bcryptCost int) *Service {
	if bcryptCost < bcrypt.MinCost {
		bcryptCost = DefaultBcryptCost
	}
	return &Service{store: st, tokens: tokens, refreshTTL: refreshTTL, bcryptCost: bcryptCost, now: time.Now}
}

// HashPassword — bcrypt-хэш с настроенной стоимостью (для seed).
func (s *Service) HashPassword(plain string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(plain), s.bcryptCost)
	return string(h), err
}

func (s *Service) Register(ctx context.Context, phone, password string) (domain.User, error) {
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return domain.User{}, err
	}
	defer tx.Rollback(ctx)
	exists, err := s.store.PhoneExists(ctx, tx, phone)
	if err != nil {
		return domain.User{}, err
	}
	if exists {
		return domain.User{}, domain.ErrDuplicatePhone
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return domain.User{}, err
	}
	now := s.now().UTC()
	u := domain.User{ID: uuid.New(), Phone: phone, PasswordHash: string(hash), Status: domain.StatusActive, Roles: []domain.UserRole{domain.RoleCustomer}, CreatedAt: now, UpdatedAt: now}
	if err := s.store.InsertUser(ctx, tx, u); err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (s *Service) Login(ctx context.Context, phone, password string) (TokenPair, error) {
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return TokenPair{}, err
	}
	defer tx.Rollback(ctx)
	u, err := s.store.UserByPhone(ctx, tx, phone)
	if errors.Is(err, domain.ErrNotFound) {
		return TokenPair{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return TokenPair{}, domain.ErrInvalidCredentials
	}
	if !u.Active() {
		return TokenPair{}, domain.ErrUserNotActive
	}
	now := s.now().UTC()
	if err := s.store.UpdateLogin(ctx, tx, u.ID, now); err != nil {
		return TokenPair{}, err
	}
	pair, err := s.issue(ctx, tx, u, now)
	if err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	return pair, nil
}

func (s *Service) Refresh(ctx context.Context, plain string) (TokenPair, error) {
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return TokenPair{}, err
	}
	defer tx.Rollback(ctx)
	now := s.now().UTC()
	current, u, err := s.validRefresh(ctx, tx, plain, now)
	if err != nil {
		return TokenPair{}, err
	}
	if err := s.store.RevokeRefresh(ctx, tx, current.ID, now); err != nil {
		return TokenPair{}, err
	}
	pair, err := s.issue(ctx, tx, u, now)
	if err != nil {
		return TokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return TokenPair{}, err
	}
	return pair, nil
}

func (s *Service) Logout(ctx context.Context, plain string) error {
	tx, err := s.store.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	now := s.now().UTC()
	current, _, err := s.validRefresh(ctx, tx, plain, now)
	if err != nil {
		return err
	}
	if err := s.store.RevokeRefresh(ctx, tx, current.ID, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) validateUser(ctx context.Context, raw string, claims *token.AccessClaims) (domain.User, error) {
	if s.validation == nil {
		return s.store.UserByID(ctx, uuid.MustParse(claims.Subject))
	}
	started := time.Now()
	defer func() { s.validation.latency.Observe(time.Since(started).Seconds()) }()
	return s.validation.user(ctx, raw, claims)
}

func (s *Service) CurrentUser(ctx context.Context, raw string) (domain.User, error) {
	claims, err := s.tokens.ValidateClaims(raw)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.validateUser(ctx, raw, claims)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return domain.User{}, domain.ErrInvalidAccessToken
	case err != nil:
		return domain.User{}, err
	case !u.Active():
		return domain.User{}, domain.ErrUserNotActive
	}
	return u, nil
}

func (s *Service) Introspect(ctx context.Context, raw string) (domain.User, bool, error) {
	u, err := s.CurrentUser(ctx, raw)
	if errors.Is(err, domain.ErrInvalidAccessToken) || errors.Is(err, domain.ErrUserNotActive) {
		return domain.User{}, false, nil
	}
	return u, err == nil, err
}

// Authorize решает, может ли владелец токена выполнить действие, по актуальным данным БД (ролям, привязке,
// статусу), а не по claims: блокировка и смена привязки действуют сразу. Недействительный токен →
// ErrInvalidAccessToken; отказ по полномочиям — Decision{Allowed:false}, не ошибка.
func (s *Service) Authorize(ctx context.Context, raw string, req domain.AuthzRequest) (domain.Decision, error) {
	claims, err := s.tokens.ValidateClaims(raw)
	if err != nil {
		return domain.Decision{}, err
	}
	u, err := s.validateUser(ctx, raw, claims)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Decision{}, domain.ErrInvalidAccessToken
	}
	if err != nil {
		return domain.Decision{}, err
	}
	return domain.Authorize(u, req)
}

// AuthorizePerimeter validates access claims and checks account status on sensitive routes.
func (s *Service) AuthorizePerimeter(ctx context.Context, raw string, roles []string, sensitive bool) (uuid.UUID, error) {
	claims, err := s.tokens.ValidateClaims(raw)
	if err != nil {
		return uuid.Nil, err
	}
	if len(roles) != 0 && !slices.ContainsFunc(claims.Roles, func(role domain.UserRole) bool {
		return slices.Contains(roles, string(role))
	}) {
		return uuid.Nil, domain.ErrPerimeterRole
	}
	id := uuid.MustParse(claims.Subject)
	if sensitive {
		u, err := s.validateUser(ctx, raw, claims)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			return uuid.Nil, domain.ErrInvalidAccessToken
		case err != nil:
			return uuid.Nil, err
		case !u.Active():
			return uuid.Nil, domain.ErrUserNotActive
		}
	}
	return id, nil
}

func (s *Service) JWKS() map[string]any { return s.tokens.JWKS() }

func (s *Service) validRefresh(ctx context.Context, tx pgx.Tx, plain string, now time.Time) (domain.RefreshToken, domain.User, error) {
	t, u, err := s.store.RefreshForUpdate(ctx, tx, refreshHash(plain))
	if errors.Is(err, domain.ErrNotFound) {
		return t, u, domain.ErrInvalidRefreshToken
	}
	if err != nil {
		return t, u, err
	}
	if t.RevokedAt != nil {
		return t, u, domain.ErrInvalidRefreshToken
	}
	if !t.ExpiresAt.After(now) {
		return t, u, domain.ErrExpiredRefreshToken
	}
	if !u.Active() {
		return t, u, domain.ErrUserNotActive
	}
	return t, u, nil
}

func (s *Service) issue(ctx context.Context, tx pgx.Tx, u domain.User, now time.Time) (TokenPair, error) {
	access, err := s.tokens.Issue(u)
	if err != nil {
		return TokenPair{}, err
	}
	bytes := make([]byte, 64)
	if _, err := rand.Read(bytes); err != nil {
		return TokenPair{}, err
	}
	plain := base64.RawURLEncoding.EncodeToString(bytes)
	t := domain.RefreshToken{ID: uuid.New(), UserID: u.ID, TokenHash: refreshHash(plain), ExpiresAt: now.Add(s.refreshTTL), CreatedAt: now}
	if err := s.store.InsertRefresh(ctx, tx, t); err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, RefreshToken: plain, TokenType: "Bearer", ExpiresIn: s.tokens.ExpiresIn()}, nil
}

func refreshHash(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
