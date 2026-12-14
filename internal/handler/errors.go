// Package handler is the HTTP layer: it parses requests, calls services and
// writes JSON responses. It contains no business rules and no SQL.
package handler

import (
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/utils"

	"check-go-fiber/internal/apperror"
)

// ErrorHandler is registered on the Fiber app, so every error returned by a
// handler ends up here and is written in the same shape:
//
//	{"error": {"code": "PRODUCT_NOT_FOUND", "message": "product 9 not found"}}
func ErrorHandler(c *fiber.Ctx, err error) error {
	var appErr *apperror.Error
	if errors.As(err, &appErr) {
		return c.Status(appErr.Status).JSON(fiber.Map{"error": appErr})
	}

	// Errors produced by Fiber itself, e.g. 404 for an unknown route.
	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		code := strings.ToUpper(strings.ReplaceAll(utils.StatusMessage(fiberErr.Code), " ", "_"))
		return c.Status(fiberErr.Code).JSON(fiber.Map{
			"error": fiber.Map{"code": code, "message": fiberErr.Message},
		})
	}

	// Anything else is unexpected: log the details, but never leak them.
	log.Printf("internal error on %s %s: %v", c.Method(), c.Path(), err)
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
		"error": fiber.Map{"code": "INTERNAL_ERROR", "message": "internal server error"},
	})
}

// parseID reads the :id route parameter and checks it is a positive integer.
func parseID(c *fiber.Ctx) (int64, error) {
	id, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperror.BadRequest("INVALID_ID", "id must be a positive integer")
	}
	return id, nil
}

// parseBody decodes the JSON request body into out.
func parseBody(c *fiber.Ctx, out any) error {
	if err := json.Unmarshal(c.Body(), out); err != nil {
		return apperror.BadRequest("INVALID_BODY", "request body must be valid JSON: "+err.Error())
	}
	return nil
}

// data wraps successful responses: {"data": ...}
func data(v any) fiber.Map {
	return fiber.Map{"data": v}
}
