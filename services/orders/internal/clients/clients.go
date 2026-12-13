// Package clients defines the order service's menu validation contract.
package clients

import (
	"errors"

	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
)

// Ошибки upstream-вызовов.
var (
	ErrNotFound    = errors.New("clients: not found")            // 404 от upstream
	ErrUnavailable = errors.New("clients: upstream unavailable") // сеть/5xx/breaker
)

// MenuLineInput — строка для проверки.
type MenuLineInput = menucatalog.Line

// MenuLine — результат проверки строки.
type MenuLine struct {
	MenuItemID string
	Name       string
	Quantity   int
	Available  bool
	UnitPrice  int64 // 0, если позиции нет (ReasonCode=ITEM_NOT_FOUND)
	LineTotal  int64
	// Modifiers — выбранные модификаторы с названием и ценой (menu ≥ 1.5.0); nil, если menu поля
	// не вернул (старая версия) или позиции нет.
	Modifiers  []domain.LineModifier
	ReasonCode string
	Reason     string
}

// MenuResult — ответ validateMenuItems.
type MenuResult struct {
	Valid       bool
	MenuVersion int64
	Currency    string
	Lines       []MenuLine
	Total       int64
}
