package menucatalog

// Коды причин недоступности (contracts/openapi/menu.yaml: ValidationReasonCode).
const (
	ReasonItemNotFound        = "ITEM_NOT_FOUND"
	ReasonItemUnavailable     = "ITEM_UNAVAILABLE"
	ReasonModifierNotFound    = "MODIFIER_NOT_FOUND"
	ReasonModifierUnavailable = "MODIFIER_UNAVAILABLE"
)

var reasonText = map[string]string{
	ReasonItemNotFound:        "Позиции нет в меню ресторана",
	ReasonItemUnavailable:     "Позиция недоступна",
	ReasonModifierNotFound:    "Модификатор не относится к позиции",
	ReasonModifierUnavailable: "Модификатор недоступен",
}

// Line — запрошенная строка заказа.
type Line struct {
	MenuItemID  string   `json:"menuItemId"`
	Quantity    int      `json:"quantity"`
	ModifierIDs []string `json:"modifierIds,omitempty"`
}

// ModifierSnap — выбранный модификатор, найденный у позиции (снимок для orders, долг №81).
type ModifierSnap struct {
	ID    string
	Name  string
	Price int64
}

// LineResult — результат проверки строки.
type LineResult struct {
	MenuItemID string
	Name       string // название позиции (снапшот для orders); пусто для ITEM_NOT_FOUND
	Quantity   int
	Available  bool
	// UnitPrice — цена за единицу с найденными модификаторами; nil, если позиции нет в меню.
	UnitPrice *int64
	LineTotal *int64
	// Modifiers — выбранные модификаторы, найденные у позиции, в порядке запроса (не nil, если позиция
	// найдена; модификатор не из этой позиции пропускается); nil для ITEM_NOT_FOUND.
	Modifiers  []ModifierSnap
	ReasonCode string
	Reason     string
}

// Result — итог проверки.
type Result struct {
	Valid bool
	Lines []LineResult
	Total int64 // сумма LineTotal доступных строк
}

// Validate сверяет строки с позициями меню (items — позиции, загруженные по запрошенным id).
// Порядок строк результата совпадает с порядком запроса. Приоритет причин:
// ITEM_NOT_FOUND > ITEM_UNAVAILABLE > MODIFIER_NOT_FOUND > MODIFIER_UNAVAILABLE.
func Validate(items map[string]Item, lines []Line) Result {
	res := Result{Valid: true, Lines: make([]LineResult, 0, len(lines))}
	for _, l := range lines {
		lr := LineResult{MenuItemID: l.MenuItemID, Quantity: l.Quantity, Available: true}
		it, ok := items[l.MenuItemID]
		if !ok {
			lr.Available, lr.ReasonCode = false, ReasonItemNotFound
		} else {
			lr.Name = it.Name
			lr.Modifiers = make([]ModifierSnap, 0, len(l.ModifierIDs))
			unit := it.Price
			if !it.Available {
				lr.Available, lr.ReasonCode = false, ReasonItemUnavailable
			}
			for _, mid := range l.ModifierIDs {
				m, found := findModifier(it, mid)
				switch {
				case !found:
					if lr.ReasonCode == "" || lr.ReasonCode == ReasonModifierUnavailable {
						lr.Available, lr.ReasonCode = false, ReasonModifierNotFound
					}
				default:
					unit += m.Price
					lr.Modifiers = append(lr.Modifiers, ModifierSnap{ID: m.ID, Name: m.Name, Price: m.Price})
					if !m.Available && lr.ReasonCode == "" {
						lr.Available, lr.ReasonCode = false, ReasonModifierUnavailable
					}
				}
			}
			total := unit * int64(l.Quantity)
			lr.UnitPrice, lr.LineTotal = &unit, &total
		}
		if lr.ReasonCode != "" {
			lr.Reason = reasonText[lr.ReasonCode]
			res.Valid = false
		} else {
			res.Total += *lr.LineTotal
		}
		res.Lines = append(res.Lines, lr)
	}
	return res
}

func findModifier(it Item, id string) (Modifier, bool) {
	for _, m := range it.Modifiers {
		if m.ID == id {
			return m, true
		}
	}
	return Modifier{}, false
}
