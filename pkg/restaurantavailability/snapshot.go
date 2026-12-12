// Package restaurantavailability defines the Kafka snapshot shared by restaurant and orders.
package restaurantavailability

import (
	"fmt"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/restaurantschedule"
)

const (
	Topic     = "restaurants.availability"
	EventType = "restaurants.availability.v1"
)

type Snapshot struct {
	RestaurantID string      `json:"restaurantId"`
	Version      int64       `json:"version"`
	ObservedAt   time.Time   `json:"observedAt"`
	Active       bool        `json:"active"`
	Timezone     string      `json:"timezone"`
	Location     *Point      `json:"location"`
	Delivery     bool        `json:"deliveryEnabled"`
	RadiusMeters int         `json:"deliveryRadiusMeters"`
	Hours        []Hours     `json:"workingHours"`
	Exceptions   []Exception `json:"scheduleExceptions"`
}

type Point struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type Hours struct {
	DayOfWeek int `json:"dayOfWeek"`
	Opens     int `json:"opensMinute"`
	Closes    int `json:"closesMinute"`
}

type Exception struct {
	Date   string `json:"date"`
	Closed bool   `json:"closed"`
	Opens  int    `json:"opensMinute"`
	Closes int    `json:"closesMinute,omitempty"`
}

func (s Snapshot) Schedule() (*restaurantschedule.Schedule, error) {
	if s.Timezone == "" || s.Timezone == "Local" || s.Hours == nil || s.Exceptions == nil {
		return nil, fmt.Errorf("timezone and both schedule arrays are required")
	}
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil, err
	}
	schedule := &restaurantschedule.Schedule{Location: loc}
	for _, h := range s.Hours {
		if h.DayOfWeek < 1 || h.DayOfWeek > 7 || !validInterval(h.Opens, h.Closes) {
			return nil, fmt.Errorf("invalid working hours for weekday %d", h.DayOfWeek)
		}
		schedule.Hours = append(schedule.Hours, restaurantschedule.WorkingHours{
			DayOfWeek: h.DayOfWeek, Interval: restaurantschedule.Interval{Opens: h.Opens, Closes: h.Closes},
		})
	}
	for _, e := range s.Exceptions {
		if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
			return nil, err
		}
		if !e.Closed && !validInterval(e.Opens, e.Closes) {
			return nil, fmt.Errorf("invalid schedule exception for %s", e.Date)
		}
		schedule.Exceptions = append(schedule.Exceptions, restaurantschedule.Exception{
			Date: e.Date, Closed: e.Closed, Interval: restaurantschedule.Interval{Opens: e.Opens, Closes: e.Closes},
		})
	}
	return schedule, nil
}

func validInterval(opens, closes int) bool {
	return opens >= 0 && opens < restaurantschedule.MinutesPerDay && opens != closes && closes > 0 && closes <= restaurantschedule.MinutesPerDay
}
