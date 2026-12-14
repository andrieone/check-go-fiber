package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"check-go-fiber/internal/apperror"
	"check-go-fiber/internal/model"
	"check-go-fiber/internal/repository"
)

// Business limits for a single order.
const (
	maxOrderLines   = 50
	maxItemQuantity = 10_000
)

// OrderStore is what the order service needs from the database.
type OrderStore interface {
	UserExists(ctx context.Context, userID int64) (bool, error)
	LockProductsForUpdate(ctx context.Context, ids []int64) ([]model.Product, error)
	DeductStock(ctx context.Context, productID int64, quantity int) error
	CreateOrder(ctx context.Context, userID, totalAmount int64) (int64, error)
	CreateOrderItem(ctx context.Context, orderID int64, item model.OrderItem) error
	GetByID(ctx context.Context, id int64) (model.Order, error)
	OrderExists(ctx context.Context, id int64) (bool, error)
	MarkCancelled(ctx context.Context, id int64) (bool, error)
	LockOrderProducts(ctx context.Context, orderID int64) error
	RestoreStock(ctx context.Context, orderID int64) error
}

// OrderReader serves read-only queries that need no transaction.
type OrderReader interface {
	List(ctx context.Context, f repository.OrderFilter) ([]model.Order, error)
	GetByID(ctx context.Context, id int64) (model.Order, error)
}

// TxFunc runs fn inside one database transaction, giving it an OrderStore
// bound to that transaction. If fn returns an error, everything fn did is
// rolled back; otherwise it is committed.
type TxFunc func(ctx context.Context, fn func(store OrderStore) error) error

type CreateOrderInput struct {
	UserID *int64           `json:"user_id"`
	Items  []OrderItemInput `json:"items"`
}

type OrderItemInput struct {
	ProductID *int64 `json:"product_id"`
	Quantity  *int   `json:"quantity"`
}

// StockShortage is returned in the error details when stock is insufficient.
type StockShortage struct {
	ProductID   int64  `json:"product_id"`
	ProductName string `json:"product_name"`
	Requested   int    `json:"requested"`
	Available   int    `json:"available"`
}

// ListOrdersInput holds the optional filters from the query string.
type ListOrdersInput struct {
	UserID *int64
	Status string
}

type OrderService struct {
	inTx   TxFunc
	reader OrderReader
}

func NewOrderService(inTx TxFunc, reader OrderReader) *OrderService {
	return &OrderService{inTx: inTx, reader: reader}
}

func (s *OrderService) List(ctx context.Context, in ListOrdersInput) ([]model.Order, error) {
	var f repository.OrderFilter
	if in.UserID != nil {
		if *in.UserID <= 0 {
			return nil, apperror.Validation(map[string]string{"user_id": "must be a positive integer"})
		}
		f.UserID = in.UserID
	}
	if in.Status != "" {
		status := strings.ToUpper(in.Status)
		if status != model.OrderStatusCompleted && status != model.OrderStatusCancelled {
			return nil, apperror.Validation(map[string]string{"status": "must be COMPLETED or CANCELLED"})
		}
		f.Status = &status
	}
	return s.reader.List(ctx, f)
}

func (s *OrderService) Get(ctx context.Context, id int64) (model.Order, error) {
	order, err := s.reader.GetByID(ctx, id)
	return order, orderError(id, err)
}

// Cancel cancels an active order and returns its stock, in one transaction.
// Cancelling an already-cancelled order returns ORDER_ALREADY_CANCELLED and
// changes nothing, so stock can never be returned twice.
func (s *OrderService) Cancel(ctx context.Context, id int64) (model.Order, error) {
	var order model.Order
	err := s.inTx(ctx, func(store OrderStore) error {
		// 1. Flip the status. Only one request can ever succeed here.
		cancelled, err := store.MarkCancelled(ctx, id)
		if err != nil {
			return err
		}

		// 2. Nothing flipped: tell the client why, and touch no stock.
		if !cancelled {
			exists, err := store.OrderExists(ctx, id)
			if err != nil {
				return err
			}
			if !exists {
				return orderNotFound(id)
			}
			return apperror.Conflict("ORDER_ALREADY_CANCELLED",
				fmt.Sprintf("order %d is already cancelled", id))
		}

		// 3. Return the stock, locking products in id order (no deadlocks).
		if err := store.LockOrderProducts(ctx, id); err != nil {
			return err
		}
		if err := store.RestoreStock(ctx, id); err != nil {
			return err
		}

		order, err = store.GetByID(ctx, id)
		return err
	})
	return order, err
}

func orderNotFound(id int64) error {
	return apperror.NotFound("ORDER_NOT_FOUND", fmt.Sprintf("order %d not found", id))
}

func orderError(id int64, err error) error {
	if errors.Is(err, repository.ErrNotFound) {
		return orderNotFound(id)
	}
	return err
}

// Create places an order. Either the whole order succeeds (stock deducted
// for every item, order saved) or nothing changes at all.
func (s *OrderService) Create(ctx context.Context, in CreateOrderInput) (model.Order, error) {
	// 1. Validate the request before touching the database.
	userID, quantities, err := validateCreateOrder(in)
	if err != nil {
		return model.Order{}, err
	}

	// Sorted ids → rows are locked in the same order by every transaction.
	ids := make([]int64, 0, len(quantities))
	for id := range quantities {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	var order model.Order
	err = s.inTx(ctx, func(store OrderStore) error {
		exists, err := store.UserExists(ctx, userID)
		if err != nil {
			return err
		}
		if !exists {
			return apperror.NotFound("USER_NOT_FOUND", fmt.Sprintf("user %d not found", userID))
		}

		// 2. Lock the product rows. Concurrent orders for the same products
		//    wait here until this transaction commits or rolls back.
		products, err := store.LockProductsForUpdate(ctx, ids)
		if err != nil {
			return err
		}
		if len(products) != len(ids) {
			return productsNotFound(ids, products)
		}

		// 3. Check every item before changing anything.
		var shortages []StockShortage
		var total int64
		items := make([]model.OrderItem, 0, len(products))
		for _, p := range products {
			qty := quantities[p.ID]
			if p.Stock < qty {
				shortages = append(shortages, StockShortage{
					ProductID: p.ID, ProductName: p.Name, Requested: qty, Available: p.Stock,
				})
				continue
			}
			if p.Price > (math.MaxInt64-total)/int64(qty) {
				return apperror.BadRequest("ORDER_TOTAL_TOO_LARGE", "order total is too large")
			}
			total += p.Price * int64(qty)
			// The price comes from the locked database row, never from the client.
			items = append(items, model.OrderItem{ProductID: p.ID, Quantity: qty, UnitPrice: p.Price})
		}
		if len(shortages) > 0 {
			return insufficientStock(shortages) // → rollback, no stock deducted
		}

		// 4. Deduct stock.
		for _, item := range items {
			if err := store.DeductStock(ctx, item.ProductID, item.Quantity); err != nil {
				return err
			}
		}

		// 5. Save the order and its items.
		orderID, err := store.CreateOrder(ctx, userID, total)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := store.CreateOrderItem(ctx, orderID, item); err != nil {
				return err
			}
		}

		order, err = store.GetByID(ctx, orderID)
		return err
	}) // 6. Commit happens here if no error was returned.

	if errors.Is(err, repository.ErrNegativeStock) {
		// Should never happen because of the row lock, but if it does the
		// database constraint stopped it and the transaction was rolled back.
		return model.Order{}, apperror.Conflict("INSUFFICIENT_STOCK", "insufficient stock")
	}
	return order, err
}

// validateCreateOrder checks the request and merges duplicate products,
// returning the user id and a map of product id → total quantity.
func validateCreateOrder(in CreateOrderInput) (int64, map[int64]int, error) {
	details := map[string]string{}

	if in.UserID == nil || *in.UserID <= 0 {
		details["user_id"] = "is required and must be a positive integer"
	}
	switch {
	case len(in.Items) == 0:
		details["items"] = "must contain at least one item"
	case len(in.Items) > maxOrderLines:
		details["items"] = fmt.Sprintf("must contain at most %d items", maxOrderLines)
	}

	quantities := make(map[int64]int, len(in.Items))
	for i, item := range in.Items {
		field := fmt.Sprintf("items[%d]", i)
		if item.ProductID == nil || *item.ProductID <= 0 {
			details[field+".product_id"] = "is required and must be a positive integer"
		}
		if item.Quantity == nil || *item.Quantity <= 0 {
			details[field+".quantity"] = "is required and must be greater than 0"
		} else if *item.Quantity > maxItemQuantity {
			details[field+".quantity"] = fmt.Sprintf("must be at most %d", maxItemQuantity)
		}
		if item.ProductID != nil && item.Quantity != nil {
			quantities[*item.ProductID] += *item.Quantity // same product twice → add up
		}
	}

	if len(details) > 0 {
		return 0, nil, apperror.Validation(details)
	}
	return *in.UserID, quantities, nil
}

func productsNotFound(ids []int64, found []model.Product) error {
	exists := make(map[int64]bool, len(found))
	for _, p := range found {
		exists[p.ID] = true
	}
	var missing []int64
	for _, id := range ids {
		if !exists[id] {
			missing = append(missing, id)
		}
	}
	err := apperror.NotFound("PRODUCT_NOT_FOUND", fmt.Sprintf("products not found: %v", missing))
	err.Details = map[string]any{"product_ids": missing}
	return err
}

// insufficientStock builds a message the frontend can show as-is, e.g.
// "Insufficient stock for Madu Hutan 500ml (available 2, requested 5)".
func insufficientStock(shortages []StockShortage) error {
	parts := make([]string, len(shortages))
	for i, s := range shortages {
		parts[i] = fmt.Sprintf("%s (available %d, requested %d)", s.ProductName, s.Available, s.Requested)
	}
	err := apperror.Conflict("INSUFFICIENT_STOCK", "Insufficient stock for "+strings.Join(parts, "; "))
	err.Details = shortages
	return err
}
