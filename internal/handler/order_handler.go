package handler

import (
	"github.com/gofiber/fiber/v2"

	"check-go-fiber/internal/service"
)

type OrderHandler struct {
	svc *service.OrderService
}

func NewOrderHandler(svc *service.OrderService) *OrderHandler {
	return &OrderHandler{svc: svc}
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
