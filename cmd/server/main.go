package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"check-go-fiber/internal/app"
	"check-go-fiber/internal/config"
	"check-go-fiber/internal/database"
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

	server := app.New(pool, app.Options{LogRequests: true})

	// Start the server in the background and wait for Ctrl+C,
	// then shut down gracefully (finish in-flight requests).
	go func() {
		if err := server.Listen(":" + cfg.Port); err != nil {
			log.Fatalf("server: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	<-quit
	log.Println("shutting down...")
	_ = server.Shutdown()
}
