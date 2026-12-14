package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"check-go-fiber/internal/model"
	"check-go-fiber/internal/repository"
	"check-go-fiber/internal/service"
)

// memProducts is a tiny in-memory ProductStore.
type memProducts struct{ items map[int64]model.Product }

func (m *memProducts) List(context.Context) ([]model.Product, error) {
	out := []model.Product{}
	for _, p := range m.items {
		out = append(out, p)
	}
	return out, nil
}

func (m *memProducts) GetByID(_ context.Context, id int64) (model.Product, error) {
	p, ok := m.items[id]
	if !ok {
		return model.Product{}, repository.ErrNotFound
	}
	return p, nil
}

func (m *memProducts) Create(_ context.Context, p repository.ProductParams) (model.Product, error) {
	created := model.Product{ID: int64(len(m.items) + 1), Name: p.Name, Price: p.Price, Stock: p.Stock}
	m.items[created.ID] = created
	return created, nil
}

func (m *memProducts) Update(_ context.Context, id int64, p repository.ProductParams) (model.Product, error) {
	if _, ok := m.items[id]; !ok {
		return model.Product{}, repository.ErrNotFound
	}
	m.items[id] = model.Product{ID: id, Name: p.Name, Price: p.Price, Stock: p.Stock}
	return m.items[id], nil
}

func (m *memProducts) AdjustStock(_ context.Context, id int64, delta int) (model.Product, error) {
	p, ok := m.items[id]
	if !ok {
		return model.Product{}, repository.ErrNotFound
	}
	if p.Stock+delta < 0 {
		return model.Product{}, repository.ErrNegativeStock
	}
	p.Stock += delta
	m.items[id] = p
	return p, nil
}

type memUsers struct{}

func (memUsers) List(context.Context) ([]model.User, error) {
	return []model.User{{ID: 1, Name: "Budi"}}, nil
}

func newTestApp() *fiber.App {
	products := &memProducts{items: map[int64]model.Product{
		1: {ID: 1, Name: "Kopi", Price: 85_000, Stock: 10},
	}}
	// Order requests in these tests fail validation before any database
	// access, so the order service needs no store.
	orders := service.NewOrderService(nil, nil)

	app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler})
	RegisterRoutes(app,
		NewUserHandler(service.NewUserService(memUsers{})),
		NewProductHandler(service.NewProductService(products)),
		NewOrderHandler(orders))
	return app
}

type errorBody struct {
	Error struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
	} `json:"error"`
}

func do(t *testing.T, app *fiber.App, method, path, body string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, raw
}

func TestErrorResponses(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"non-numeric id", "GET", "/api/products/abc", "", 400, "INVALID_ID"},
		{"zero id", "GET", "/api/products/0", "", 400, "INVALID_ID"},
		{"unknown product", "GET", "/api/products/99", "", 404, "PRODUCT_NOT_FOUND"},
		{"malformed JSON", "POST", "/api/products", `{"name":`, 400, "INVALID_BODY"},
		{"wrong JSON type", "POST", "/api/products", `{"name":"X","price":"mahal","stock":1}`, 400, "INVALID_BODY"},
		{"invalid product", "POST", "/api/products", `{"name":"","price":-1}`, 400, "VALIDATION_ERROR"},
		{"restock below zero", "PATCH", "/api/products/1/stock", `{"delta":-11}`, 409, "INSUFFICIENT_STOCK"},
		{"invalid order", "POST", "/api/orders", `{"items":[]}`, 400, "VALIDATION_ERROR"},
		{"invalid order filter", "GET", "/api/orders?user_id=abc", "", 400, "VALIDATION_ERROR"},
		{"unknown route", "GET", "/api/nope", "", 404, "NOT_FOUND"},
	}
	app := newTestApp()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, raw := do(t, app, tt.method, tt.path, tt.body)
			assert.Equal(t, tt.wantStatus, status)

			var body errorBody
			require.NoError(t, json.Unmarshal(raw, &body), string(raw))
			assert.Equal(t, tt.wantCode, body.Error.Code)
			assert.NotEmpty(t, body.Error.Message)
		})
	}
}

func TestValidationErrorListsEveryField(t *testing.T) {
	status, raw := do(t, newTestApp(), "POST", "/api/products", `{"name":"","price":-1}`)
	require.Equal(t, http.StatusBadRequest, status)

	var body errorBody
	require.NoError(t, json.Unmarshal(raw, &body))
	assert.Equal(t, map[string]any{
		"name": "is required", "price": "must be 0 or more", "stock": "is required",
	}, body.Error.Details)
}

func TestCreateAndRestockProduct(t *testing.T) {
	app := newTestApp()

	status, raw := do(t, app, "POST", "/api/products", `{"name":"  Teh  ","price":45000,"stock":3}`)
	require.Equal(t, http.StatusCreated, status, string(raw))
	var created struct{ Data model.Product }
	require.NoError(t, json.Unmarshal(raw, &created))
	assert.Equal(t, "Teh", created.Data.Name, "name is trimmed")

	status, raw = do(t, app, "PATCH", "/api/products/1/stock", `{"delta":5}`)
	require.Equal(t, http.StatusOK, status, string(raw))
	var restocked struct{ Data model.Product }
	require.NoError(t, json.Unmarshal(raw, &restocked))
	assert.Equal(t, 15, restocked.Data.Stock)
}

func TestListUsers(t *testing.T) {
	status, raw := do(t, newTestApp(), "GET", "/api/users", "")
	require.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"data":[{"id":1,"name":"Budi","email":"","created_at":"0001-01-01T00:00:00Z"}]}`, string(raw))
}
