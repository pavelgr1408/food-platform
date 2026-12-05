package mock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// productionStore сохраняет очередь одного экземпляра учебного мока.
// Пустой путь оставляет очередь в памяти.
type productionStore string

func (s productionStore) load() (map[string]*prodOrder, error) {
	orders := make(map[string]*prodOrder)
	if s == "" {
		return orders, nil
	}
	data, err := os.ReadFile(string(s))
	if errors.Is(err, os.ErrNotExist) {
		return orders, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read production state: %w", err)
	}
	if err := json.Unmarshal(data, &orders); err != nil {
		return nil, fmt.Errorf("decode production state: %w", err)
	}
	if orders == nil {
		return nil, errors.New("production state must contain an order map")
	}
	for id, order := range orders {
		if order == nil || order.ID != id || (!order.Cancelled && (order.RestaurantID == "" || order.Revision < 1)) {
			return nil, errors.New("invalid order in production state")
		}
	}
	return orders, nil
}

func (s productionStore) save(orders map[string]*prodOrder) error {
	if s == "" {
		return nil
	}
	if orders == nil {
		orders = map[string]*prodOrder{}
	}
	path := string(s)
	file, err := os.CreateTemp(filepath.Dir(path), ".production-state-*")
	if err != nil {
		return fmt.Errorf("create production state: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := json.NewEncoder(file).Encode(orders); err != nil {
		return fmt.Errorf("encode production state: %w", err)
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync production state: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close production state: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace production state: %w", err)
	}
	return nil
}

// saveOrderLocked сохраняет ревизию и прогресс до коммита Kafka и отправки снимка.
// Адрес записи остаётся прежним: запланированный таймер относится к тому же заказу.
func (m *productionMock) saveOrderLocked(next prodOrder) (*prodOrder, error) {
	order, exists := m.orders[next.ID]
	if !exists {
		order = &prodOrder{}
		m.orders[next.ID] = order
	}
	previous := *order
	*order = next
	if err := m.store.save(m.orders); err != nil {
		*order = previous
		if !exists {
			delete(m.orders, next.ID)
		}
		return nil, err
	}
	return order, nil
}
