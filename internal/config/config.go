// Package config loads application settings from environment variables.
package config

import (
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port        string
	DatabaseURL string
}

// Load reads settings from the environment. A .env file in the working
// directory is loaded first if it exists (handy for local development).
func Load() Config {
	_ = godotenv.Load() // ignore error: .env is optional

	return Config{
		Port:        getEnv("PORT", "8080"),
		DatabaseURL: getEnv("DATABASE_URL", "postgres://postgres:@localhost:5432/order_stock?sslmode=disable"),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
