package handler

import "github.com/gofiber/fiber/v2"

// RegisterRoutes lists every API endpoint in one place.
func RegisterRoutes(app *fiber.App, users *UserHandler, products *ProductHandler, orders *OrderHandler) {
	api := app.Group("/api")

	api.Get("/users", users.List)

	api.Get("/products", products.List)
	api.Post("/products", products.Create)
	api.Get("/products/:id", products.Get)
	api.Put("/products/:id", products.Update)
	api.Patch("/products/:id/stock", products.AdjustStock)

	api.Get("/orders", orders.List)
	api.Post("/orders", orders.Create)
	api.Get("/orders/:id", orders.Get)
	api.Post("/orders/:id/cancel", orders.Cancel)
}
