// Package app builds the Fiber application. It is shared by cmd/server and
// the integration tests, so tests exercise exactly what runs in production.
package app

import (
	"context"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"check-go-fiber/internal/handler"
	"check-go-fiber/internal/repository"
	"check-go-fiber/internal/service"
)

type Options struct {
	LogRequests bool // off in tests to keep output readable
}

// New wires the layers, repository (SQL) → service (rules) → handler (HTTP),
// and returns a ready-to-listen Fiber app.
func New(pool *pgxpool.Pool, opts Options) *fiber.App {
	userRepo := repository.NewUserRepository(pool)
	productRepo := repository.NewProductRepository(pool)

	userHandler := handler.NewUserHandler(service.NewUserService(userRepo))
	productHandler := handler.NewProductHandler(service.NewProductService(productRepo))

	// Orders run inside a transaction: BeginFunc commits if fn returns nil
	// and rolls back if it returns an error (or panics).
	orderTx := func(ctx context.Context, fn func(service.OrderStore) error) error {
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			return fn(repository.NewOrderRepository(tx))
		})
	}
	orderReader := repository.NewOrderRepository(pool) // reads need no transaction
	orderHandler := handler.NewOrderHandler(service.NewOrderService(orderTx, orderReader))

	app := fiber.New(fiber.Config{
		AppName:      "Order & Stock API",
		ErrorHandler: handler.ErrorHandler, // one JSON error format for every error
	})
	app.Use(recover.New()) // turn panics into 500 responses instead of crashing
	if opts.LogRequests {
		app.Use(logger.New()) // log every request
	}
	app.Use(cors.New()) // allow a frontend on another port to call the API

	app.Get("/health", func(c *fiber.Ctx) error {
		if err := pool.Ping(c.Context()); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).
				JSON(fiber.Map{"status": "down", "error": err.Error()})
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})

	handler.RegisterRoutes(app, userHandler, productHandler, orderHandler)
	return app
}
