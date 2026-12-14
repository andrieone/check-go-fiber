package handler

import (
	"github.com/gofiber/fiber/v2"

	"check-go-fiber/internal/service"
)

type ProductHandler struct {
	svc *service.ProductService
}

func NewProductHandler(svc *service.ProductService) *ProductHandler {
	return &ProductHandler{svc: svc}
}

// List handles GET /api/products
func (h *ProductHandler) List(c *fiber.Ctx) error {
	products, err := h.svc.List(c.UserContext())
	if err != nil {
		return err
	}
	return c.JSON(data(products))
}

// Get handles GET /api/products/:id
func (h *ProductHandler) Get(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	product, err := h.svc.Get(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(data(product))
}

// Create handles POST /api/products
func (h *ProductHandler) Create(c *fiber.Ctx) error {
	var in service.ProductInput
	if err := parseBody(c, &in); err != nil {
		return err
	}
	product, err := h.svc.Create(c.UserContext(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(data(product))
}

// Update handles PUT /api/products/:id (replaces name, price and stock)
func (h *ProductHandler) Update(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	var in service.ProductInput
	if err := parseBody(c, &in); err != nil {
		return err
	}
	product, err := h.svc.Update(c.UserContext(), id, in)
	if err != nil {
		return err
	}
	return c.JSON(data(product))
}

// AdjustStock handles PATCH /api/products/:id/stock with body {"delta": 10}
func (h *ProductHandler) AdjustStock(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	var in service.StockInput
	if err := parseBody(c, &in); err != nil {
		return err
	}
	product, err := h.svc.AdjustStock(c.UserContext(), id, in)
	if err != nil {
		return err
	}
	return c.JSON(data(product))
}
