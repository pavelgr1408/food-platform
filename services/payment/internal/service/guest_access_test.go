package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/services/payment/internal/service"
)

func TestGuestPaymentRequiresCurrentOrderAccess(t *testing.T) {
	e := newEnv(t)
	guest := e.order(t, "online", "", 54990)
	account := e.order(t, "online", "customer-fixture", 54990)
	result := guestaccess.ErrDenied
	verifications := 0
	svc := service.New(service.Deps{Pool: e.pool, Config: service.Config{OrderReplicaWait: -1}, GuestVerifier: func(_ context.Context, id string) error {
		if id != guest {
			t.Fatal("account order was sent to the guest verifier")
		}
		verifications++
		return result
	}})
	if _, err := svc.Methods(ctx, "", guest); !service.IsOrderNotFound(err) {
		t.Fatal("guest payment methods accepted a denied key")
	}
	result = nil
	if _, err := svc.Methods(ctx, "", guest); err != nil {
		t.Fatal(err)
	}
	result = errors.New("orders unavailable")
	if err := svc.AuthorizeCustomerOrder(ctx, "", guest); code(t, err) != "ORDERS_UNAVAILABLE" {
		t.Fatal("payment replay must fail closed on verifier errors")
	}
	if _, err := svc.Methods(ctx, "customer-fixture", account); err != nil || verifications != 3 {
		t.Fatalf("account access depended on the guest verifier: %v", err)
	}
}
