package service

import (
	"context"
	"sort"

	"check-go-fiber/internal/model"
	"check-go-fiber/internal/repository"
)

// fakeOrderStore is an in-memory OrderStore for unit tests. It records the
// calls that matter so tests can check what the service did.
type fakeOrderStore struct {
	users    map[int64]bool
	products map[int64]*model.Product
	orders   map[int64]*model.Order
	nextID   int64

	lockedIDs   []int64 // ids passed to LockProductsForUpdate
	deductCalls int
}

func newFakeStore() *fakeOrderStore {
	return &fakeOrderStore{
		users: map[int64]bool{1: true},
		products: map[int64]*model.Product{
			1: {ID: 1, Name: "Kopi", Price: 85_000, Stock: 10},
			2: {ID: 2, Name: "Teh", Price: 45_000, Stock: 25},
			5: {ID: 5, Name: "Kacang Mete", Price: 65_000, Stock: 2},
		},
		orders: map[int64]*model.Order{},
	}
}

// inTx runs fn directly against the fake (no real transaction needed).
func (f *fakeOrderStore) inTx(_ context.Context, fn func(OrderStore) error) error {
	return fn(f)
}

func (f *fakeOrderStore) UserExists(_ context.Context, id int64) (bool, error) {
	return f.users[id], nil
}

func (f *fakeOrderStore) LockProductsForUpdate(_ context.Context, ids []int64) ([]model.Product, error) {
	f.lockedIDs = append([]int64(nil), ids...)
	var out []model.Product
	for _, id := range ids {
		if p, ok := f.products[id]; ok {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (f *fakeOrderStore) DeductStock(_ context.Context, id int64, qty int) error {
	f.deductCalls++
	f.products[id].Stock -= qty
	return nil
}

func (f *fakeOrderStore) CreateOrder(_ context.Context, userID, total int64) (int64, error) {
	f.nextID++
	f.orders[f.nextID] = &model.Order{
		ID: f.nextID, UserID: userID, TotalAmount: total, Status: model.OrderStatusCompleted,
	}
	return f.nextID, nil
}

func (f *fakeOrderStore) CreateOrderItem(_ context.Context, orderID int64, item model.OrderItem) error {
	o := f.orders[orderID]
	item.Subtotal = item.UnitPrice * int64(item.Quantity)
	o.Items = append(o.Items, item)
	o.TotalItems += item.Quantity
	return nil
}

func (f *fakeOrderStore) GetByID(_ context.Context, id int64) (model.Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return model.Order{}, repository.ErrNotFound
	}
	return *o, nil
}

func (f *fakeOrderStore) List(_ context.Context, _ repository.OrderFilter) ([]model.Order, error) {
	return nil, nil
}

func (f *fakeOrderStore) OrderExists(_ context.Context, id int64) (bool, error) {
	_, ok := f.orders[id]
	return ok, nil
}

func (f *fakeOrderStore) MarkCancelled(_ context.Context, id int64) (bool, error) {
	o, ok := f.orders[id]
	if !ok || o.Status != model.OrderStatusCompleted {
		return false, nil
	}
	o.Status = model.OrderStatusCancelled
	return true, nil
}

func (f *fakeOrderStore) LockOrderProducts(_ context.Context, _ int64) error { return nil }

func (f *fakeOrderStore) RestoreStock(_ context.Context, id int64) error {
	for _, item := range f.orders[id].Items {
		f.products[item.ProductID].Stock += item.Quantity
	}
	return nil
}
