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

// OrderFilter narrows List; nil fields mean "no filter".
type OrderFilter struct {
	UserID *int64
	Status *string
}

// List returns orders newest first, without items (use GetByID for those).
func (r *OrderRepository) List(ctx context.Context, f OrderFilter) ([]model.Order, error) {
	rows, err := r.db.Query(ctx, orderSelect+`
		WHERE ($1::bigint IS NULL OR o.user_id = $1)
		  AND ($2::text   IS NULL OR o.status  = $2)
		ORDER BY o.created_at DESC, o.id DESC`, f.UserID, f.Status)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[model.Order])
}

func (r *OrderRepository) OrderExists(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders WHERE id = $1)`, id).Scan(&exists)
	return exists, err
}

// MarkCancelled flips a COMPLETED order to CANCELLED and reports whether it
// did. This conditional UPDATE is what makes cancellation idempotent:
//
//   - the UPDATE locks the order row, so concurrent cancels run one at a time;
//   - after the first commits, the others re-check "status = 'COMPLETED'",
//     no longer match, and affect 0 rows, so they never return stock.
func (r *OrderRepository) MarkCancelled(ctx context.Context, id int64) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE orders
		SET status = $2, cancelled_at = now()
		WHERE id = $1 AND status = $3`,
		id, model.OrderStatusCancelled, model.OrderStatusCompleted)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// LockOrderProducts locks the products of an order in id order, the same
// order CreateOrder uses, so a cancel and a new order can never deadlock.
func (r *OrderRepository) LockOrderProducts(ctx context.Context, orderID int64) error {
	_, err := r.db.Exec(ctx, `
		SELECT p.id
		FROM products p
		JOIN order_items oi ON oi.product_id = p.id
		WHERE oi.order_id = $1
		ORDER BY p.id
		FOR UPDATE OF p`, orderID)
	return err
}

// RestoreStock adds every item's quantity of the order back to its product.
func (r *OrderRepository) RestoreStock(ctx context.Context, orderID int64) error {
	_, err := r.db.Exec(ctx, `
		UPDATE products p
		SET stock = p.stock + oi.quantity, updated_at = now()
		FROM order_items oi
		WHERE oi.order_id = $1 AND p.id = oi.product_id`, orderID)
	return translate(err)
}

// orderSelect is shared by GetByID and List.
const orderSelect = `
	SELECT o.id, o.user_id, u.name AS user_name, o.status, o.total_amount,
	       (SELECT COALESCE(SUM(oi.quantity), 0)::int
	          FROM order_items oi WHERE oi.order_id = o.id) AS total_items,
	       o.created_at, o.cancelled_at
	FROM orders o
	JOIN users u ON u.id = o.user_id`
