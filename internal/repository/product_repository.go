package repository

import (
	"context"

	"github.com/jackc/pgx/v5"

	"check-go-fiber/internal/model"
)

const productColumns = `id, name, price, stock, created_at, updated_at`

// ProductParams are the writable fields of a product.
type ProductParams struct {
	Name  string
	Price int64
	Stock int
}

type ProductRepository struct {
	db DBTX
}

func NewProductRepository(db DBTX) *ProductRepository {
	return &ProductRepository{db: db}
}

func (r *ProductRepository) List(ctx context.Context) ([]model.Product, error) {
	rows, err := r.db.Query(ctx, `SELECT `+productColumns+` FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[model.Product])
}

func (r *ProductRepository) GetByID(ctx context.Context, id int64) (model.Product, error) {
	return r.queryOne(ctx, `SELECT `+productColumns+` FROM products WHERE id = $1`, id)
}

func (r *ProductRepository) Create(ctx context.Context, p ProductParams) (model.Product, error) {
	return r.queryOne(ctx, `
		INSERT INTO products (name, price, stock)
		VALUES ($1, $2, $3)
		RETURNING `+productColumns,
		p.Name, p.Price, p.Stock)
}

func (r *ProductRepository) Update(ctx context.Context, id int64, p ProductParams) (model.Product, error) {
	return r.queryOne(ctx, `
		UPDATE products
		SET name = $2, price = $3, stock = $4, updated_at = now()
		WHERE id = $1
		RETURNING `+productColumns,
		id, p.Name, p.Price, p.Stock)
}

// AdjustStock adds delta (may be negative) to the current stock in a single
// atomic statement. Because the database computes "stock + delta" itself,
// two concurrent restocks can never overwrite each other. If the result
// would be negative, the CHECK constraint rejects it (ErrNegativeStock).
func (r *ProductRepository) AdjustStock(ctx context.Context, id int64, delta int) (model.Product, error) {
	return r.queryOne(ctx, `
		UPDATE products
		SET stock = stock + $2, updated_at = now()
		WHERE id = $1
		RETURNING `+productColumns,
		id, delta)
}

func (r *ProductRepository) queryOne(ctx context.Context, sql string, args ...any) (model.Product, error) {
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return model.Product{}, translate(err)
	}
	p, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[model.Product])
	return p, translate(err)
}
