package service

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/store"
)

func (s *Service) checkCustomerAccess(ctx context.Context, db store.DBTX, order domain.Order, userID string) error {
	if order.OwnerUserID != "" {
		if order.OwnerUserID == userID {
			return nil
		}
		return errOrderNotFound
	}
	if !s.cfg.RequireGuestAccess {
		return nil
	}
	p := authclient.FromContext(ctx)
	a := Actor{Staff: p.HasRole(authclient.RoleStaff, authclient.RoleFranchiseOwner, authclient.RoleHQStaff),
		HQ: p.HasRole(authclient.RoleHQStaff), Restaurants: p.Restaurants}
	if a.Can(order.RestaurantID) {
		return nil
	}
	_, err := s.guestKeyExpiry(ctx, db, order.ID, guestaccess.Key(ctx))
	return err
}

func (s *Service) GuestKeyExpiry(ctx context.Context, id, key string) (time.Time, error) {
	return s.guestKeyExpiry(ctx, s.pool, id, key)
}

func (s *Service) guestKeyExpiry(ctx context.Context, db store.DBTX, id, key string) (time.Time, error) {
	hash, ok := guestaccess.Hash(key)
	if !ok || !validUUID(id) {
		return time.Time{}, errOrderNotFound
	}
	until, err := s.st.GuestKeyExpiry(ctx, db, id, hash, s.now())
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, errOrderNotFound
	}
	return until, err
}

func (s *Service) IssueGuestRecovery(ctx context.Context, actor Actor, id string) (string, time.Time, error) {
	if err := actor.requireStaff(); err != nil {
		return "", time.Time{}, err
	}
	if !validUUID(id) {
		return "", time.Time{}, errOrderNotFound
	}
	code := guestaccess.NewKey()
	hash, _ := guestaccess.Hash(code)
	until := s.now().Add(guestaccess.RecoveryTTL)
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		order, err := s.staffOrder(ctx, tx, actor, id, true)
		if err != nil {
			return err
		}
		if order.OwnerUserID != "" {
			return errOrderNotFound
		}
		return s.st.SaveGuestRecovery(ctx, tx, id, hash, until)
	})
	if err != nil {
		return "", time.Time{}, err
	}
	s.log.InfoContext(ctx, "guest recovery issued", "order_id", id, "actor_id", actor.UserID)
	return code, until, nil
}

func (s *Service) RedeemGuestRecovery(ctx context.Context, id, code string) (string, time.Time, error) {
	codeHash, ok := guestaccess.Hash(code)
	if !ok || !validUUID(id) {
		return "", time.Time{}, errOrderNotFound
	}
	key := guestaccess.NewKey()
	keyHash, _ := guestaccess.Hash(key)
	now := s.now()
	until := now.Add(guestaccess.Lifetime)
	ok, err := s.st.RedeemGuestRecovery(ctx, s.pool, id, codeHash, keyHash, now, until)
	if err != nil {
		return "", time.Time{}, err
	}
	if !ok {
		return "", time.Time{}, errOrderNotFound
	}
	s.log.InfoContext(ctx, "guest access recovered", "order_id", id)
	return key, until, nil
}
