package domain

import "github.com/pavelgr1408/food-platform/pkg/restaurantschedule"

// Restaurant — ресторан сети.
type Restaurant struct {
	ID               string
	Name             string
	City             string
	Address          string
	ImageURL         string // https-ссылка на фото; пусто — фото нет
	Location         Point
	Timezone         string
	DeliveryEnabled  bool
	DeliveryRadiusM  int
	Active           bool
	Schedule         restaurantschedule.Schedule
	DistanceM        *int // заполняется при поиске с центром
	DeliveryInRadius bool // центр попадает в зону доставки (при поиске с центром)
}
