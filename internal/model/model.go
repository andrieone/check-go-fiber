// Package model holds the data shapes shared by all layers.
// `db` tags map database columns, `json` tags shape the API response.
package model

import "time"

type User struct {
	ID        int64     `db:"id"         json:"id"`
	Name      string    `db:"name"       json:"name"`
	Email     string    `db:"email"      json:"email"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

const (
	OrderStatusCompleted = "COMPLETED"
	OrderStatusCancelled = "CANCELLED"
)

type Order struct {
	ID          int64       `db:"id"           json:"id"`
	UserID      int64       `db:"user_id"      json:"user_id"`
	UserName    string      `db:"user_name"    json:"user_name"`
	Status      string      `db:"status"       json:"status"`
	TotalAmount int64       `db:"total_amount" json:"total_amount"`
	TotalItems  int         `db:"total_items"  json:"total_items"` // sum of quantities
	CreatedAt   time.Time   `db:"created_at"   json:"created_at"`
	CancelledAt *time.Time  `db:"cancelled_at" json:"cancelled_at"` // nil while active
	Items       []OrderItem `db:"-"            json:"items,omitempty"`
}

type OrderItem struct {
	ID          int64  `db:"id"           json:"id"`
	ProductID   int64  `db:"product_id"   json:"product_id"`
	ProductName string `db:"product_name" json:"product_name"`
	Quantity    int    `db:"quantity"     json:"quantity"`
	UnitPrice   int64  `db:"unit_price"   json:"unit_price"` // price at purchase time
	Subtotal    int64  `db:"subtotal"     json:"subtotal"`
}

type Product struct {
	ID        int64     `db:"id"         json:"id"`
	Name      string    `db:"name"       json:"name"`
	Price     int64     `db:"price"      json:"price"` // whole rupiah
	Stock     int       `db:"stock"      json:"stock"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}
