package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"check-go-fiber/internal/apperror"
	"check-go-fiber/internal/model"
	"check-go-fiber/internal/repository"
)

const maxProductNameLength = 200

// ProductStore is what the service needs from the database. It is an
// interface so unit tests can pass a fake instead of a real database.
type ProductStore interface {
	List(ctx context.Context) ([]model.Product, error)
	GetByID(ctx context.Context, id int64) (model.Product, error)
	Create(ctx context.Context, p repository.ProductParams) (model.Product, error)
	Update(ctx context.Context, id int64, p repository.ProductParams) (model.Product, error)
	AdjustStock(ctx context.Context, id int64, delta int) (model.Product, error)
}

// ProductInput is the request body for create and update. Pointers let us
// tell "field missing" (nil) apart from "field is 0".
type ProductInput struct {
	Name  string `json:"name"`
	Price *int64 `json:"price"`
	Stock *int   `json:"stock"`
}

// StockInput is the request body for restocking: a positive delta adds
// stock, a negative delta removes it (e.g. damaged goods).
type StockInput struct {
	Delta *int `json:"delta"`
}

type ProductService struct {
	products ProductStore
}

func NewProductService(products ProductStore) *ProductService {
	return &ProductService{products: products}
}

func (s *ProductService) List(ctx context.Context) ([]model.Product, error) {
	return s.products.List(ctx)
}

func (s *ProductService) Get(ctx context.Context, id int64) (model.Product, error) {
	p, err := s.products.GetByID(ctx, id)
	return p, productError(id, err)
}

func (s *ProductService) Create(ctx context.Context, in ProductInput) (model.Product, error) {
	params, err := validateProduct(in)
	if err != nil {
		return model.Product{}, err
	}
	p, err := s.products.Create(ctx, params)
	return p, productError(0, err)
}

func (s *ProductService) Update(ctx context.Context, id int64, in ProductInput) (model.Product, error) {
	params, err := validateProduct(in)
	if err != nil {
		return model.Product{}, err
	}
	p, err := s.products.Update(ctx, id, params)
	return p, productError(id, err)
}

func (s *ProductService) AdjustStock(ctx context.Context, id int64, in StockInput) (model.Product, error) {
	switch {
	case in.Delta == nil:
		return model.Product{}, apperror.Validation(map[string]string{"delta": "is required"})
	case *in.Delta == 0:
		return model.Product{}, apperror.Validation(map[string]string{"delta": "must not be 0"})
	case *in.Delta > math.MaxInt32 || *in.Delta < -math.MaxInt32:
		return model.Product{}, apperror.Validation(map[string]string{"delta": "is too large"})
	}
	p, err := s.products.AdjustStock(ctx, id, *in.Delta)
	return p, productError(id, err)
}

func validateProduct(in ProductInput) (repository.ProductParams, error) {
	details := map[string]string{}

	name := strings.TrimSpace(in.Name)
	switch {
	case name == "":
		details["name"] = "is required"
	case utf8.RuneCountInString(name) > maxProductNameLength:
		details["name"] = fmt.Sprintf("must be at most %d characters", maxProductNameLength)
	}

	switch {
	case in.Price == nil:
		details["price"] = "is required"
	case *in.Price < 0:
		details["price"] = "must be 0 or more"
	}

	switch {
	case in.Stock == nil:
		details["stock"] = "is required"
	case *in.Stock < 0:
		details["stock"] = "must be 0 or more"
	case *in.Stock > math.MaxInt32:
		details["stock"] = "is too large"
	}

	if len(details) > 0 {
		return repository.ProductParams{}, apperror.Validation(details)
	}
	return repository.ProductParams{Name: name, Price: *in.Price, Stock: *in.Stock}, nil
}

// productError converts repository errors into client-facing errors.
func productError(id int64, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repository.ErrNotFound):
		return apperror.NotFound("PRODUCT_NOT_FOUND", fmt.Sprintf("product %d not found", id))
	case errors.Is(err, repository.ErrNegativeStock):
		return apperror.Conflict("INSUFFICIENT_STOCK", "stock cannot go below 0")
	case errors.Is(err, repository.ErrOutOfRange):
		return apperror.Validation(map[string]string{"stock": "is too large"})
	default:
		return err
	}
}
