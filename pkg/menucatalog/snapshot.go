package menucatalog

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	Topic           = "menus.snapshot"
	EventType       = "menus.snapshot.v1"
	RefreshInterval = 30 * time.Second
	MaxAge          = 2 * time.Minute
)

type Snapshot struct {
	Menu
	ObservedAt time.Time `json:"observedAt"`
}

// DecodeSnapshot rejects incomplete Kafka payloads, including absent price or
// availability fields that would otherwise decode to valid Go zero values.
func DecodeSnapshot(payload []byte) (Snapshot, error) {
	var required struct {
		Categories []struct {
			Items []struct {
				Price     *int64
				Available *bool
				Modifiers []struct {
					Price     *int64
					Available *bool
				}
			}
		}
	}
	var snapshot Snapshot
	if err := json.Unmarshal(payload, &required); err != nil {
		return snapshot, err
	}
	for _, category := range required.Categories {
		for _, item := range category.Items {
			if item.Price == nil || item.Available == nil {
				return snapshot, errors.New("menu snapshot item is missing price or availability")
			}
			for _, modifier := range item.Modifiers {
				if modifier.Price == nil || modifier.Available == nil {
					return snapshot, errors.New("menu snapshot modifier is missing price or availability")
				}
			}
		}
	}
	err := json.Unmarshal(payload, &snapshot)
	return snapshot, err
}
