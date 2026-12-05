package service

import (
	"testing"

	"github.com/pavelgr1408/food-platform/services/delivery/internal/domain"
)

func TestDeliveryVisibilityByOwnerAndRestaurant(t *testing.T) {
	delivery := domain.Delivery{OwnerUserID: "owner", RestaurantID: "r1"}
	for _, test := range []struct {
		name  string
		actor Actor
		want  bool
	}{
		{"guest", Actor{}, false},
		{"owner", Actor{UserID: "owner"}, true},
		{"other account", Actor{UserID: "other"}, false},
		{"restaurant staff", Actor{Staff: true, Restaurants: []string{"r1"}}, true},
		{"staff from other restaurant", Actor{Staff: true, Restaurants: []string{"r2"}}, false},
		{"head office staff", Actor{Staff: true, HQ: true}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.actor.visible(delivery); got != test.want {
				t.Fatalf("delivery visible = %t, want %t", got, test.want)
			}
			guestDelivery := delivery
			guestDelivery.OwnerUserID = ""
			if !test.actor.visible(guestDelivery) {
				t.Fatal("current guest delivery must be visible to a holder of its order ID")
			}
		})
	}
}
