package repository

import (
	"context"

	"github.com/jackc/pgx/v5"

	"check-go-fiber/internal/model"
)

// OrderRepository is normally created with a transaction (pgx.Tx) as its
// DBTX, so all of its writes commit or roll back together.
type OrderRepository struct {
	db DBTX
}

func NewOrderRepository(db DBTX) *OrderRepository {
	return &OrderRepository{db: db}
}

func (r *OrderRepository) UserExists(ctx context.Context, userID int64) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)`, userID).Scan(&exists)
	return exists, err
}

// LockProductsForUpdate reads the given products and locks their rows until
// the transaction ends. Another transaction that wants to change the same
// products must wait, so the stock we check here cannot change before we
// deduct it.
//
// ORDER BY id makes every transaction lock rows in the same order. Without
// it, order A could lock product 1 then wait for 2 while order B holds 2 and
// waits for 1: a deadlock.
//
// Products that do not exist are simply missing from the result.
func (r *OrderRepository) LockProductsForUpdate(ctx context.Context, ids []int64) ([]model.Product, error) {
	rows, err := r.db.Query(ctx, `
		SELECT `+productColumns+`
		FROM products
		WHERE id = ANY($1)
		ORDER BY id
		FOR UPDATE`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[model.Product])
}

// DeductStock subtracts quantity from a product. The service checks stock
// first; the CHECK (stock >= 0) constraint is a last line of defence.
func (r *OrderRepository) DeductStock(ctx context.Context, productID int64, quantity int) error {
	_, err := r.db.Exec(ctx, `
		UPDATE products
		SET stock = stock - $2, updated_at = now()
		WHERE id = $1`, productID, quantity)
	return translate(err)
}

// CreateOrder inserts the order header and returns its new id.
func (r *OrderRepository) CreateOrder(ctx context.Context, userID, totalAmount int64) (int64, error) {
	var id int64
	err := r.db.QueryRow(ctx, `
		INSERT INTO orders (user_id, total_amount, status)
		VALUES ($1, $2, $3)
		RETURNING id`, userID, totalAmount, model.OrderStatusCompleted).Scan(&id)
	return id, err
}

func (r *OrderRepository) CreateOrderItem(ctx context.Context, orderID int64, item model.OrderItem) error {
	_, err := r.db.Exec(ctx, `
		INSERT INTO order_items (order_id, product_id, quantity, unit_price)
		VALUES ($1, $2, $3, $4)`, orderID, item.ProductID, item.Quantity, item.UnitPrice)
	return err
}

// GetByID returns an order with its user name and items.
func (r *OrderRepository) GetByID(ctx context.Context, id int64) (model.Order, error) {
	rows, err := r.db.Query(ctx, orderSelect+` WHERE o.id = $1`, id)
	if err != nil {
		return model.Order{}, err
	}
	order, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[model.Order])
	if err != nil {
		return model.Order{}, translate(err)
	}

	rows, err = r.db.Query(ctx, `
		SELECT oi.id, oi.product_id, p.name AS product_name, oi.quantity, oi.unit_price,
		       oi.quantity * oi.unit_price AS subtotal
		FROM order_items oi
		JOIN products p ON p.id = oi.product_id
		WHERE oi.order_id = $1
		ORDER BY oi.id`, id)
	if err != nil {
		return model.Order{}, err
	}
	order.Items, err = pgx.CollectRows(rows, pgx.RowToStructByName[model.OrderItem])
	return order, err
}

// orderSelect is shared by GetByID and (in the next step) List.
const orderSelect = `
	SELECT o.id, o.user_id, u.name AS user_name, o.status, o.total_amount,
	       (SELECT COALESCE(SUM(oi.quantity), 0)::int
	          FROM order_items oi WHERE oi.order_id = o.id) AS total_items,
	       o.created_at, o.cancelled_at
	FROM orders o
	JOIN users u ON u.id = o.user_id`
