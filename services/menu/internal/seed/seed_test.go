package seed

import (
	"reflect"
	"testing"

	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
)

func TestEmbeddedSeed(t *testing.T) {
	ms, err := Menus()
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 7 {
		t.Fatalf("menus: %d", len(ms))
	}
	ids := map[string]bool{}
	byRestaurant := map[string]map[string]menucatalog.Item{}
	markID := func(id string) {
		t.Helper()
		if ids[id] {
			t.Fatalf("duplicate id %s", id)
		}
		ids[id] = true
	}
	for _, m := range ms {
		if len(m.Categories) < 8 || len(m.Categories) > 9 || m.Currency != "RUB" {
			t.Fatalf("%s: категории=%d, валюта=%s", m.RestaurantID, len(m.Categories), m.Currency)
		}
		items := make(map[string]menucatalog.Item)
		for _, c := range m.Categories {
			markID(c.ID)
			if len(c.Items) < 5 || len(c.Items) > 10 {
				t.Errorf("%s / %s: позиций %d", m.RestaurantID, c.Name, len(c.Items))
			}
			for _, it := range c.Items {
				markID(it.ID)
				if it.Name == "" || it.Description == "" || it.Price <= 0 || it.ImageURL != "" {
					t.Errorf("%s / %s: неполные данные или внешний URL", m.RestaurantID, it.ID)
				}
				items[it.ID] = it
				for _, md := range it.Modifiers {
					markID(md.ID)
				}
			}
		}
		byRestaurant[m.RestaurantID] = items
	}

	const (
		tverskaya = "a1000000-0000-4000-8000-000000000001"
		arbat     = "a1000000-0000-4000-8000-000000000002"
		nevsky    = "a1000000-0000-4000-8000-000000000004"
		noMenu    = "a1000000-0000-4000-8000-000000000006"
	)
	if _, ok := byRestaurant[noMenu]; ok {
		t.Fatal("фикстура без меню получила меню")
	}
	if other, err := Menus(); err != nil || !reflect.DeepEqual(ms, other) {
		t.Fatal("повторная загрузка seed изменила меню")
	}
	burger := ID(tverskaya, "item", "blt-classic")
	bacon := ID(tverskaya, "modifier", "blt-classic/extra-bacon")
	good := menucatalog.Validate(byRestaurant[tverskaya], []menucatalog.Line{
		{MenuItemID: burger, Quantity: 2, ModifierIDs: []string{bacon}},
	})
	if !good.Valid || good.Total != 87600 {
		t.Fatalf("две позиции с беконом: %+v", good)
	}
	brownie := ID(tverskaya, "item", "brownie")
	arbatBrownie := ID(arbat, "item", "brownie")
	bad := menucatalog.Validate(byRestaurant[tverskaya], []menucatalog.Line{
		{MenuItemID: brownie, Quantity: 1},
		{MenuItemID: arbatBrownie, Quantity: 1},
	})
	if bad.Valid || bad.Lines[0].ReasonCode != menucatalog.ReasonItemUnavailable || bad.Lines[1].ReasonCode != menucatalog.ReasonItemNotFound {
		t.Fatalf("стоп-лист и чужая позиция: %+v", bad)
	}
	if !byRestaurant[arbat][arbatBrownie].Available {
		t.Error("стоп-лист Тверской повлиял на Арбат")
	}
	for _, point := range []struct{ id, reason string }{{arbat, menucatalog.ReasonModifierUnavailable}, {nevsky, ""}} {
		cheeseBurger := menucatalog.Validate(byRestaurant[point.id], []menucatalog.Line{{
			MenuItemID: ID(point.id, "item", "blt-classic"), Quantity: 1,
			ModifierIDs: []string{ID(point.id, "modifier", "blt-classic/cheddar")},
		}})
		if cheeseBurger.Lines[0].ReasonCode != point.reason {
			t.Errorf("%s: доступность чеддера %+v", point.id, cheeseBurger)
		}
	}
}

func TestIDsAreDeterministic(t *testing.T) {
	a := ID("r", "item", "x")
	if a != ID("r", "item", "x") || a == ID("r2", "item", "x") || a == ID("r", "category", "x") {
		t.Fatal("ID must be deterministic and scoped")
	}
}

func TestParseRejectsBad(t *testing.T) {
	for i, b := range []string{
		`{"templates":{},"restaurants":[{"restaurantId":"a1000000-0000-4000-8000-000000000001","template":"nope"}]}`,
		`{"templates":{"t":[]},"restaurants":[{"restaurantId":"bad","template":"t"}]}`,
		`{"templates":{"t":[{"category":"c","items":[{"key":"k","name":"n","price":-1}]}]},"restaurants":[{"restaurantId":"a1000000-0000-4000-8000-000000000001","template":"t"}]}`,
		`{"templates":{"t":[{"category":"c","items":[{"key":"k","name":"n","price":1}]}]},"restaurants":[{"restaurantId":"a1000000-0000-4000-8000-000000000001","template":"t","unavailable":["typo"]}]}`,
	} {
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}

func TestParseRejectsBadImageURL(t *testing.T) {
	for _, u := range []string{"http://x.example/a.jpg", "javascript:alert(1)", "https://x.example/a b.jpg"} {
		b := `{"templates":{"t":[{"category":"c","items":[{"key":"k","name":"n","imageUrl":"` + u + `","price":1}]}]},"restaurants":[{"restaurantId":"a1000000-0000-4000-8000-000000000001","template":"t"}]}`
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("imageUrl %q must be rejected", u)
		}
	}
}
