package httpapi_test

import (
	"fmt"

	"github.com/pavelgr1408/food-platform/services/orders/internal/clients"
	"github.com/pavelgr1408/food-platform/services/orders/internal/restaurant"
)

type clients_info = restaurant.Info

var errUnavailable = fmt.Errorf("%w: menu down", clients.ErrUnavailable)
