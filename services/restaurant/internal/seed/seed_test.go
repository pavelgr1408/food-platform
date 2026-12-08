package seed

import (
	"testing"
	"time"
)

func TestEmbeddedSeedIsValid(t *testing.T) {
	rs, err := Restaurants()
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 8 {
		t.Fatalf("restaurants: %d", len(rs))
	}
	active := 0
	ids := make(map[string]bool)
	cities := make(map[string]int)
	for _, r := range rs {
		if ids[r.ID] || r.ImageURL != "" {
			t.Errorf("%s: дублированный ID или внешний URL", r.ID)
		}
		ids[r.ID] = true
		if r.Active {
			active++
			cities[r.City]++
			if len(r.Schedule.Hours) == 0 {
				t.Errorf("%s: no working hours", r.Name)
			}
		}
	}
	if active != 7 || cities["Москва"] != 4 || cities["Санкт-Петербург"] != 2 || cities["Казань"] != 1 {
		t.Fatalf("активные рестораны: %d, по городам: %v", active, cities)
	}
}

func TestParseRejectsBadData(t *testing.T) {
	bad := []string{
		`[{"id":"x","name":"n","timezone":"Europe/Moscow"}]`,
		`[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Mars/Base","deliveryEnabled":false}]`,
		`[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Europe/Moscow","deliveryEnabled":true,"deliveryRadiusMeters":0}]`,
		`[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Europe/Moscow","deliveryEnabled":false,"hours":[{"days":[8],"opensAt":"09:00","closesAt":"10:00"}]}]`,
		`[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Europe/Moscow","deliveryEnabled":false,"hours":[{"days":[1],"opensAt":"09:00","closesAt":"09:00"}]}]`,
		`[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Europe/Moscow","deliveryEnabled":false,"hours":[{"days":[1],"opensAt":"24:00","closesAt":"10:00"}]}]`,
	}
	for i, b := range bad {
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}

func TestParseRejectsBadImageURL(t *testing.T) {
	for _, u := range []string{"http://x.example/a.jpg", "javascript:alert(1)", "https://x.example/a b.jpg"} {
		b := `[{"id":"a1000000-0000-4000-8000-000000000001","name":"n","timezone":"Europe/Moscow","deliveryEnabled":false,"imageUrl":"` + u + `"}]`
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("imageUrl %q must be rejected", u)
		}
	}
}

func TestDemoScheduleCoversPickupSlots(t *testing.T) {
	restaurants, err := Restaurants()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name              string
		restaurantID      string
		day, hour, minute int
		want              bool
	}{
		{"Арбат после полуночи", "002", 12, 1, 0, true},
		{"Арбат, интервал заходит за закрытие", "002", 12, 1, 45, false},
		{"Невский ночью", "004", 12, 2, 0, true},
		{"Васильевский ночью", "008", 12, 2, 0, false},
		{"Сокол в 09:00 в пятницу", "007", 11, 9, 0, true},
		{"Сокол в 09:00 в субботу", "007", 12, 9, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "a1000000-0000-4000-8000-000000000" + tc.restaurantID
			for _, r := range restaurants {
				if r.ID == id {
					from := time.Date(2026, 12, tc.day, tc.hour, tc.minute, 0, 0, r.Schedule.Location)
					if got := r.Schedule.Covers(from, from.Add(30*time.Minute)); got != tc.want {
						t.Errorf("слот с %v: got %t, want %t", from, got, tc.want)
					}
					return
				}
			}
			t.Fatalf("нет ресторана %s", id)
		})
	}
}
