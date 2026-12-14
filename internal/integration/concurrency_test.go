package integration

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runConcurrently starts n goroutines that call fn at (almost) the same time
// and returns how often each HTTP status was returned.
func runConcurrently(t *testing.T, n int, fn func(i int) (response, error)) map[int]int {
	t.Helper()
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		results = map[int]int{}
		start   = make(chan struct{})
	)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start // wait so all goroutines fire together
			resp, err := fn(i)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				results[-1]++
				t.Errorf("request %d: %v", i, err)
				return
			}
			if resp.Status >= 500 {
				t.Errorf("request %d: %d %s", i, resp.Status, resp.Error.Message)
			}
			results[resp.Status]++
		}(i)
	}
	close(start)
	wg.Wait()
	return results
}

func TestConcurrentOrders_NeverOversell(t *testing.T) {
	resetDB(t)
	const buyers = 30 // product 1 has only 10 in stock

	results := runConcurrently(t, buyers, func(int) (response, error) {
		return call("POST", "/api/orders", orderBody(1, line{ProductID: 1, Quantity: 1}))
	})

	assert.Equal(t, map[int]int{201: 10, 409: 20}, results)
	assert.Equal(t, 0, stockOf(t, 1))
	assert.Equal(t, 10, countOrders(t, "COMPLETED"))
}

func TestConcurrentCancels_ReturnStockOnce(t *testing.T) {
	resetDB(t)
	orderID := placeOrder(t, 1, line{ProductID: 1, Quantity: 3})
	path := fmt.Sprintf("/api/orders/%d/cancel", orderID)

	results := runConcurrently(t, 20, func(int) (response, error) {
		return call("POST", path, nil)
	})

	assert.Equal(t, map[int]int{200: 1, 409: 19}, results)
	assert.Equal(t, 10, stockOf(t, 1), "7 + 3, returned only once")
}

// Orders list products in opposite orders while other orders on the same
// products are being cancelled. Without consistent lock ordering this
// produces PostgreSQL deadlock errors (500s).
func TestMixedOrdersAndCancels_NoDeadlocks(t *testing.T) {
	resetDB(t)

	var toCancel []int64
	for i := 0; i < 10; i++ {
		toCancel = append(toCancel, placeOrder(t, 1, line{ProductID: 1, Quantity: 1}, line{ProductID: 3, Quantity: 1}))
	}

	results := runConcurrently(t, 30, func(i int) (response, error) {
		switch {
		case i < 10:
			return call("POST", fmt.Sprintf("/api/orders/%d/cancel", toCancel[i]), nil)
		case i%2 == 0:
			return call("POST", "/api/orders", orderBody(2, line{ProductID: 1, Quantity: 1}, line{ProductID: 3, Quantity: 1}))
		default:
			return call("POST", "/api/orders", orderBody(2, line{ProductID: 3, Quantity: 1}, line{ProductID: 1, Quantity: 1}))
		}
	})

	assert.Zero(t, results[500], "no deadlocks or server errors")
	assert.Equal(t, 10, results[200], "all cancels succeed")

	// Whatever the interleaving, stock must equal seed minus what is still sold.
	var mismatches int
	require.NoError(t, pool.QueryRow(context.Background(), `
		WITH seed(id, stock) AS (VALUES (1, 10), (2, 2), (3, 25))
		SELECT count(*)
		FROM seed s
		JOIN products p ON p.id = s.id
		WHERE p.stock <> s.stock - COALESCE((
			SELECT SUM(oi.quantity)
			FROM order_items oi JOIN orders o ON o.id = oi.order_id
			WHERE oi.product_id = p.id AND o.status = 'COMPLETED'), 0)`).Scan(&mismatches))
	assert.Zero(t, mismatches, "stock matches completed orders for every product")
}
