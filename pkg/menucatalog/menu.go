// Package menucatalog — модель меню и чистая логика проверки позиций (без I/O).
// Деньги — int64 копейки (ADR-13), float не используется.
package menucatalog

// Modifier — опция позиции.
type Modifier struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Price     int64  `json:"price"`
	Available bool   `json:"available"`
}

// Item — позиция меню.
type Item struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	ImageURL    string     `json:"imageUrl,omitempty"` // https-ссылка на фото; пусто — фото нет
	Price       int64      `json:"price"`
	Available   bool       `json:"available"`
	Modifiers   []Modifier `json:"modifiers"`
}

// Category — категория меню.
type Category struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items []Item `json:"items"`
}

// Menu — меню ресторана.
type Menu struct {
	RestaurantID string     `json:"restaurantId"`
	Version      int64      `json:"version"`
	Currency     string     `json:"currency"`
	Categories   []Category `json:"categories"`
}
