package service

import (
	"context"
	"math"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"check-go-fiber/internal/model"
	"check-go-fiber/internal/repository"
)

func TestValidateProduct(t *testing.T) {
	tests := []struct {
		name        string
		in          ProductInput
		wantInvalid []string // empty = valid
	}{
		{"valid", ProductInput{Name: "Kopi", Price: ptr[int64](1000), Stock: ptr(5)}, nil},
		{"free item with no stock is valid", ProductInput{Name: "Bonus", Price: ptr[int64](0), Stock: ptr(0)}, nil},
		{"missing everything", ProductInput{}, []string{"name", "price", "stock"}},
		{"blank name", ProductInput{Name: "   ", Price: ptr[int64](1), Stock: ptr(1)}, []string{"name"}},
		{"name too long", ProductInput{Name: strings.Repeat("a", 201), Price: ptr[int64](1), Stock: ptr(1)}, []string{"name"}},
		{"negative price", ProductInput{Name: "X", Price: ptr[int64](-1), Stock: ptr(1)}, []string{"price"}},
		{"negative stock", ProductInput{Name: "X", Price: ptr[int64](1), Stock: ptr(-1)}, []string{"stock"}},
		{"stock too large", ProductInput{Name: "X", Price: ptr[int64](1), Stock: ptr(math.MaxInt32 + 1)}, []string{"stock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := validateProduct(tt.in)
			if len(tt.wantInvalid) == 0 {
				require.NoError(t, err)
				assert.Equal(t, strings.TrimSpace(tt.in.Name), params.Name)
				return
			}
			appErr := requireAppError(t, err, http.StatusBadRequest, "VALIDATION_ERROR")
			details := appErr.Details.(map[string]string)
			assert.Len(t, details, len(tt.wantInvalid))
			for _, field := range tt.wantInvalid {
				assert.Contains(t, details, field)
			}
		})
	}
}

// fakeProductStore returns a fixed error so we can test error mapping.
type fakeProductStore struct{ err error }

func (f fakeProductStore) List(context.Context) ([]model.Product, error) { return nil, f.err }
func (f fakeProductStore) GetByID(context.Context, int64) (model.Product, error) {
	return model.Product{}, f.err
}
func (f fakeProductStore) Create(context.Context, repository.ProductParams) (model.Product, error) {
	return model.Product{}, f.err
}
func (f fakeProductStore) Update(context.Context, int64, repository.ProductParams) (model.Product, error) {
	return model.Product{}, f.err
}
func (f fakeProductStore) AdjustStock(context.Context, int64, int) (model.Product, error) {
	return model.Product{}, f.err
}

func TestProductService_MapsRepositoryErrors(t *testing.T) {
	ctx := context.Background()

	_, err := NewProductService(fakeProductStore{err: repository.ErrNotFound}).Get(ctx, 7)
	appErr := requireAppError(t, err, http.StatusNotFound, "PRODUCT_NOT_FOUND")
	assert.Equal(t, "product 7 not found", appErr.Message)

	_, err = NewProductService(fakeProductStore{err: repository.ErrNegativeStock}).
		AdjustStock(ctx, 1, StockInput{Delta: ptr(-100)})
	requireAppError(t, err, http.StatusConflict, "INSUFFICIENT_STOCK")
}

func TestAdjustStock_ValidatesDelta(t *testing.T) {
	svc := NewProductService(fakeProductStore{})
	for name, in := range map[string]StockInput{
		"missing":   {},
		"zero":      {Delta: ptr(0)},
		"too large": {Delta: ptr(math.MaxInt32 + 1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := svc.AdjustStock(context.Background(), 1, in)
			requireAppError(t, err, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
}
