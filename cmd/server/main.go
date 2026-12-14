package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/jackc/pgx/v5"

	"check-go-fiber/internal/config"
	"check-go-fiber/internal/database"
	"check-go-fiber/internal/handler"
	"check-go-fiber/internal/repository"
	"check-go-fiber/internal/service"
)

func main() {
	cfg := config.Load()

	pool, err := database.Connect(context.Background(), cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()
	log.Println("connected to PostgreSQL")

	if err := database.Migrate(context.Background(), pool); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	// Wire the layers: repository (SQL) → service (rules) → handler (HTTP).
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
	app.Use(logger.New())  // log every request
	app.Use(cors.New())    // allow a frontend on another port to call the API

	app.Get("/health", func(c *fiber.Ctx) error {
		if err := pool.Ping(c.Context()); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).
				JSON(fiber.Map{"status": "down", "error": err.Error()})
		}
		return c.JSON(fiber.Map{"status": "ok"})
	})

	handler.RegisterRoutes(app, userHandler, productHandler, orderHandler)

	// Start the server in the background and wait for Ctrl+C,
	// then shut down gracefully (finish in-flight requests).
	go func() {
		if err := app.Listen(":" + cfg.Port); err != nil {
			log.Fatalf("server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	log.Println("shutting down...")
	_ = app.Shutdown()
}
