package memory

import (
	"context"
	"errors"
	"testing"

	"example.com/order-service/internal/order"
)

func TestRepository(t *testing.T) {
	ctx := context.Background()
	repo := NewOrderRepository()
	empty, err := repo.List(ctx)
	if err != nil || len(empty) != 0 || empty == nil {
		t.Fatalf("empty list: %v, %v", empty, err)
	}
	input := order.Order{Items: []order.Item{{Name: "A", Quantity: 1, Price: 100}}, Status: order.StatusNew, History: []order.StatusChange{{Status: order.StatusNew}}}
	first, err := repo.Create(ctx, input)
	if err != nil || first.ID != 1 {
		t.Fatalf("first order: %v, %v", first, err)
	}
	second, err := repo.Create(ctx, input)
	if err != nil || second.ID != 2 {
		t.Fatalf("second order: %v, %v", second, err)
	}
	input.Items[0].Name = "changed"
	first.History[0].Status = order.StatusCancelled
	values, err := repo.List(ctx)
	if err != nil || len(values) != 2 || values[0].ID != 1 || values[1].ID != 2 {
		t.Fatalf("list: %v, %v", values, err)
	}
	values[0].Items[0].Name = "changed again"
	stored, err := repo.GetByID(ctx, 1)
	if err != nil || stored.Items[0].Name != "A" || stored.History[0].Status != order.StatusNew {
		t.Fatalf("stored: %v, %v", stored, err)
	}
	stored.Status = order.StatusProcessing
	updated, err := repo.Update(ctx, stored, order.StatusNew)
	if err != nil || updated.Status != order.StatusProcessing {
		t.Fatalf("update: %v, %v", updated, err)
	}
	updated.Items[0].Name = "changed again"
	got, err := repo.GetByID(ctx, 1)
	if err != nil || got.Status != order.StatusProcessing || got.Items[0].Name != "A" {
		t.Fatalf("updated order: %v, %v", got, err)
	}
	if _, err := repo.GetByID(ctx, 999); !errors.Is(err, order.ErrOrderNotFound) {
		t.Fatalf("missing order: %v", err)
	}
	if _, err := repo.Update(ctx, order.Order{ID: 999}, order.StatusNew); !errors.Is(err, order.ErrOrderNotFound) {
		t.Fatalf("missing update: %v", err)
	}
}
