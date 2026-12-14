package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"check-go-fiber/internal/apperror"
	"check-go-fiber/internal/model"
)

func ptr[T any](v T) *T { return &v }

func item(productID int64, qty int) OrderItemInput {
	return OrderItemInput{ProductID: ptr(productID), Quantity: ptr(qty)}
}

// requireAppError asserts err is an *apperror.Error with the given status and code.
func requireAppError(t *testing.T, err error, status int, code string) *apperror.Error {
	t.Helper()
	var appErr *apperror.Error
	require.True(t, errors.As(err, &appErr), "expected *apperror.Error, got %v", err)
	assert.Equal(t, status, appErr.Status)
	assert.Equal(t, code, appErr.Code)
	return appErr
}

func TestValidateCreateOrder(t *testing.T) {
	tests := []struct {
		name        string
		in          CreateOrderInput
		wantInvalid []string // field names expected in the error details
	}{
		{"missing everything", CreateOrderInput{}, []string{"user_id", "items"}},
		{"zero user id", CreateOrderInput{UserID: ptr[int64](0), Items: []OrderItemInput{item(1, 1)}}, []string{"user_id"}},
		{"quantity zero", CreateOrderInput{UserID: ptr[int64](1), Items: []OrderItemInput{item(1, 0)}}, []string{"items[0].quantity"}},
		{"negative quantity", CreateOrderInput{UserID: ptr[int64](1), Items: []OrderItemInput{item(1, -3)}}, []string{"items[0].quantity"}},
		{"quantity too large", CreateOrderInput{UserID: ptr[int64](1), Items: []OrderItemInput{item(1, maxItemQuantity+1)}}, []string{"items[0].quantity"}},
		{"missing product id", CreateOrderInput{UserID: ptr[int64](1), Items: []OrderItemInput{{Quantity: ptr(1)}}}, []string{"items[0].product_id"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := validateCreateOrder(tt.in)
			appErr := requireAppError(t, err, http.StatusBadRequest, "VALIDATION_ERROR")
			details := appErr.Details.(map[string]string)
			for _, field := range tt.wantInvalid {
				assert.Contains(t, details, field)
			}
		})
	}
}

func TestValidateCreateOrder_MergesDuplicateProducts(t *testing.T) {
	_, quantities, err := validateCreateOrder(CreateOrderInput{
		UserID: ptr[int64](1),
		Items:  []OrderItemInput{item(1, 2), item(2, 1), item(1, 3)},
	})
	require.NoError(t, err)
	assert.Equal(t, map[int64]int{1: 5, 2: 1}, quantities)
}

func TestCreateOrder_DeductsStockAndUsesDatabasePrices(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)

	order, err := svc.Create(context.Background(), CreateOrderInput{
		UserID: ptr[int64](1),
		Items:  []OrderItemInput{item(5, 1), item(1, 3)},
	})

	require.NoError(t, err)
	assert.Equal(t, model.OrderStatusCompleted, order.Status)
	assert.Equal(t, int64(3*85_000+1*65_000), order.TotalAmount)
	assert.Equal(t, 7, store.products[1].Stock, "10 - 3")
	assert.Equal(t, 1, store.products[5].Stock, "2 - 1")
	assert.Equal(t, []int64{1, 5}, store.lockedIDs, "products must be locked in id order")
}

func TestCreateOrder_InsufficientStock_DeductsNothing(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)

	// Product 1 has enough stock, product 5 does not (2 < 5).
	_, err := svc.Create(context.Background(), CreateOrderInput{
		UserID: ptr[int64](1),
		Items:  []OrderItemInput{item(1, 1), item(5, 5)},
	})

	appErr := requireAppError(t, err, http.StatusConflict, "INSUFFICIENT_STOCK")
	assert.Equal(t, []StockShortage{
		{ProductID: 5, ProductName: "Kacang Mete", Requested: 5, Available: 2},
	}, appErr.Details)
	assert.Contains(t, appErr.Message, "Kacang Mete (available 2, requested 5)")

	assert.Zero(t, store.deductCalls, "no stock may be deducted")
	assert.Equal(t, 10, store.products[1].Stock)
	assert.Equal(t, 2, store.products[5].Stock)
	assert.Empty(t, store.orders, "no order may be created")
}

func TestCreateOrder_UnknownUser(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)

	_, err := svc.Create(context.Background(), CreateOrderInput{
		UserID: ptr[int64](99), Items: []OrderItemInput{item(1, 1)},
	})

	requireAppError(t, err, http.StatusNotFound, "USER_NOT_FOUND")
	assert.Zero(t, store.deductCalls)
}

func TestCreateOrder_UnknownProducts(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)

	_, err := svc.Create(context.Background(), CreateOrderInput{
		UserID: ptr[int64](1), Items: []OrderItemInput{item(1, 1), item(98, 1), item(99, 1)},
	})

	appErr := requireAppError(t, err, http.StatusNotFound, "PRODUCT_NOT_FOUND")
	assert.Equal(t, map[string]any{"product_ids": []int64{98, 99}}, appErr.Details)
	assert.Zero(t, store.deductCalls)
}

func TestCancelOrder_ReturnsStockOnce(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)
	ctx := context.Background()

	order, err := svc.Create(ctx, CreateOrderInput{UserID: ptr[int64](1), Items: []OrderItemInput{item(1, 3)}})
	require.NoError(t, err)
	require.Equal(t, 7, store.products[1].Stock)

	cancelled, err := svc.Cancel(ctx, order.ID)
	require.NoError(t, err)
	assert.Equal(t, model.OrderStatusCancelled, cancelled.Status)
	assert.Equal(t, 10, store.products[1].Stock, "7 + 3")

	_, err = svc.Cancel(ctx, order.ID)
	requireAppError(t, err, http.StatusConflict, "ORDER_ALREADY_CANCELLED")
	assert.Equal(t, 10, store.products[1].Stock, "second cancel must not return stock again")
}

func TestCancelOrder_NotFound(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)

	_, err := svc.Cancel(context.Background(), 404)
	requireAppError(t, err, http.StatusNotFound, "ORDER_NOT_FOUND")
}

func TestListOrders_ValidatesFilters(t *testing.T) {
	store := newFakeStore()
	svc := NewOrderService(store.inTx, store)
	ctx := context.Background()

	_, err := svc.List(ctx, ListOrdersInput{Status: "shipped"})
	requireAppError(t, err, http.StatusBadRequest, "VALIDATION_ERROR")

	_, err = svc.List(ctx, ListOrdersInput{UserID: ptr[int64](-1)})
	requireAppError(t, err, http.StatusBadRequest, "VALIDATION_ERROR")

	_, err = svc.List(ctx, ListOrdersInput{Status: "cancelled"}) // case-insensitive
	assert.NoError(t, err)
}
