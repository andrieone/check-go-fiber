// Package integration tests the whole API against a real PostgreSQL database.
//
// They run only when TEST_DATABASE_URL is set, e.g.
//
//	TEST_DATABASE_URL=postgres://postgres:@localhost:5432/order_stock_test?sslmode=disable
//
// Every test wipes the tables, so the database name must contain "test".
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"check-go-fiber/internal/app"
	"check-go-fiber/internal/database"
)

var (
	pool   *pgxpool.Pool
	server *fiber.App
)

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		fmt.Println("integration tests skipped: TEST_DATABASE_URL is not set")
		os.Exit(0)
	}
	if !strings.Contains(url, "test") {
		log.Fatal("refusing to run: TEST_DATABASE_URL must point to a database whose name contains 'test'")
	}

	ctx := context.Background()
	var err error
	if pool, err = database.Connect(ctx, url); err != nil {
		log.Fatalf("connect: %v", err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	server = app.New(pool, app.Options{})

	code := m.Run()
	pool.Close()
	os.Exit(code)
}

// resetDB empties all tables and inserts a known set of data:
// users 1 and 2; products 1 (stock 10), 2 (stock 2), 3 (stock 25).
func resetDB(t *testing.T) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
		TRUNCATE order_items, orders, products, users RESTART IDENTITY CASCADE;
		INSERT INTO users (name, email) VALUES ('Budi', 'budi@test'), ('Siti', 'siti@test');
		INSERT INTO products (name, price, stock) VALUES
			('Kopi', 85000, 10),
			('Kacang Mete', 65000, 2),
			('Teh', 45000, 25);`)
	require.NoError(t, err)
}

func stockOf(t *testing.T, productID int64) int {
	t.Helper()
	var stock int
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT stock FROM products WHERE id = $1`, productID).Scan(&stock))
	return stock
}

func countOrders(t *testing.T, status string) int {
	t.Helper()
	var n int
	require.NoError(t, pool.QueryRow(context.Background(),
		`SELECT count(*) FROM orders WHERE status = $1`, status).Scan(&n))
	return n
}

type response struct {
	Status int
	Data   json.RawMessage `json:"data"`
	Error  struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// call sends a request through the real app (no network) and decodes the reply.
// It is safe to use from several goroutines at once.
func call(method, path string, body any) (response, error) {
	var buf io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return response{}, err
		}
		buf = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")

	resp, err := server.Test(req, -1)
	if err != nil {
		return response{}, err
	}
	defer resp.Body.Close()

	var out response
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return response{}, fmt.Errorf("decode %q: %w", raw, err)
	}
	out.Status = resp.StatusCode
	return out, nil
}

func mustCall(t *testing.T, method, path string, body any) response {
	t.Helper()
	resp, err := call(method, path, body)
	require.NoError(t, err)
	return resp
}

type line struct {
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity"`
}

func orderBody(userID int64, lines ...line) map[string]any {
	return map[string]any{"user_id": userID, "items": lines}
}

// placeOrder creates an order that must succeed and returns its id.
func placeOrder(t *testing.T, userID int64, lines ...line) int64 {
	t.Helper()
	resp := mustCall(t, "POST", "/api/orders", orderBody(userID, lines...))
	require.Equal(t, 201, resp.Status, resp.Error.Message)
	var order struct{ ID int64 }
	require.NoError(t, json.Unmarshal(resp.Data, &order))
	return order.ID
}
