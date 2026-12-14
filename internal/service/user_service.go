// Package service holds business rules. It knows nothing about HTTP or SQL.
package service

import (
	"context"

	"check-go-fiber/internal/model"
)

type UserStore interface {
	List(ctx context.Context) ([]model.User, error)
}

type UserService struct {
	users UserStore
}

func NewUserService(users UserStore) *UserService {
	return &UserService{users: users}
}

func (s *UserService) List(ctx context.Context) ([]model.User, error) {
	return s.users.List(ctx)
}
