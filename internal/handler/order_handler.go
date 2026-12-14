package handler

import (
	"strconv"

	"github.com/gofiber/fiber/v2"

	"check-go-fiber/internal/apperror"
	"check-go-fiber/internal/service"
)

type OrderHandler struct {
	svc *service.OrderService
}

func NewOrderHandler(svc *service.OrderService) *OrderHandler {
	return &OrderHandler{svc: svc}
}

// List handles GET /api/orders?user_id=1&status=COMPLETED (both optional)
func (h *OrderHandler) List(c *fiber.Ctx) error {
	in := service.ListOrdersInput{Status: c.Query("status")}
	if raw := c.Query("user_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return apperror.Validation(map[string]string{"user_id": "must be a positive integer"})
		}
		in.UserID = &id
	}

	orders, err := h.svc.List(c.UserContext(), in)
	if err != nil {
		return err
	}
	return c.JSON(data(orders))
}

// Get handles GET /api/orders/:id
func (h *OrderHandler) Get(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	order, err := h.svc.Get(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(data(order))
}

// Create handles POST /api/orders
func (h *OrderHandler) Create(c *fiber.Ctx) error {
	var in service.CreateOrderInput
	if err := parseBody(c, &in); err != nil {
		return err
	}
	order, err := h.svc.Create(c.UserContext(), in)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(data(order))
}

// Cancel handles POST /api/orders/:id/cancel
func (h *OrderHandler) Cancel(c *fiber.Ctx) error {
	id, err := parseID(c)
	if err != nil {
		return err
	}
	order, err := h.svc.Cancel(c.UserContext(), id)
	if err != nil {
		return err
	}
	return c.JSON(data(order))
}
