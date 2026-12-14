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

type Product struct {
	ID        int64     `db:"id"         json:"id"`
	Name      string    `db:"name"       json:"name"`
	Price     int64     `db:"price"      json:"price"` // whole rupiah
	Stock     int       `db:"stock"      json:"stock"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}
