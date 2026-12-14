package integration

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The four stock rules from the requirements, using their exact numbers.

func TestRule1_OrderDeductsStock(t *testing.T) {
	resetDB(t)
	require.Equal(t, 10, stockOf(t, 1))

	placeOrder(t, 1, line{ProductID: 1, Quantity: 3})

	assert.Equal(t, 7, stockOf(t, 1), "initial 10, ordered 3 → 7")
}

func TestRule2_InsufficientStockFailsAndDeductsNothing(t *testing.T) {
	resetDB(t)

	// Product 3 has enough, product 2 does not (available 2, requested 5).
	resp := mustCall(t, "POST", "/api/orders", orderBody(1,
		line{ProductID: 3, Quantity: 1},
		line{ProductID: 2, Quantity: 5}))

	assert.Equal(t, 409, resp.Status)
	assert.Equal(t, "INSUFFICIENT_STOCK", resp.Error.Code)
	assert.Contains(t, resp.Error.Message, "Kacang Mete (available 2, requested 5)")
	assert.Equal(t, 2, stockOf(t, 2), "stock stays 2")
	assert.Equal(t, 25, stockOf(t, 3), "the item that had enough stock is not deducted either")
	assert.Zero(t, countOrders(t, "COMPLETED"), "no order is saved")
}

func TestRule3_CancelReturnsStock(t *testing.T) {
	resetDB(t)
	orderID := placeOrder(t, 1, line{ProductID: 1, Quantity: 3})
	require.Equal(t, 7, stockOf(t, 1))

	resp := mustCall(t, "POST", fmt.Sprintf("/api/orders/%d/cancel", orderID), nil)

	require.Equal(t, 200, resp.Status, resp.Error.Message)
	var order struct{ Status string }
	require.NoError(t, json.Unmarshal(resp.Data, &order))
	assert.Equal(t, "CANCELLED", order.Status)
	assert.Equal(t, 10, stockOf(t, 1), "remaining 7, cancelled 3 → 10")
}

func TestRule4_CancellingTwiceReturnsStockOnce(t *testing.T) {
	resetDB(t)
	orderID := placeOrder(t, 1, line{ProductID: 1, Quantity: 3})
	path := fmt.Sprintf("/api/orders/%d/cancel", orderID)

	require.Equal(t, 200, mustCall(t, "POST", path, nil).Status)
	second := mustCall(t, "POST", path, nil)

	assert.Equal(t, 409, second.Status)
	assert.Equal(t, "ORDER_ALREADY_CANCELLED", second.Error.Code)
	assert.Equal(t, 10, stockOf(t, 1), "stock returned exactly once")
}

func TestOrderPricesComeFromDatabase(t *testing.T) {
	resetDB(t)
	orderID := placeOrder(t, 1, line{ProductID: 1, Quantity: 2}, line{ProductID: 3, Quantity: 1})

	// Changing the price later must not change the existing order.
	resp := mustCall(t, "PUT", "/api/products/1", map[string]any{"name": "Kopi", "price": 1, "stock": 8})
	require.Equal(t, 200, resp.Status)

	resp = mustCall(t, "GET", fmt.Sprintf("/api/orders/%d", orderID), nil)
	require.Equal(t, 200, resp.Status)
	var order struct {
		TotalAmount int64  `json:"total_amount"`
		TotalItems  int    `json:"total_items"`
		UserName    string `json:"user_name"`
		Items       []struct {
			UnitPrice int64 `json:"unit_price"`
		}
	}
	require.NoError(t, json.Unmarshal(resp.Data, &order))
	assert.Equal(t, int64(2*85000+45000), order.TotalAmount)
	assert.Equal(t, 3, order.TotalItems)
	assert.Equal(t, "Budi", order.UserName)
	assert.Equal(t, int64(85000), order.Items[0].UnitPrice)
}
