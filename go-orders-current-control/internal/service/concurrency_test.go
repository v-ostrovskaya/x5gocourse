package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/memory"
	"example.com/order-service/internal/service"
)

func TestConcurrentStatusUpdates(t *testing.T) {
	ctx := context.Background()
	svc := service.NewOrderService(memory.NewOrderRepository())
	value, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateStatus(ctx, value.ID, order.StatusProcessing); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, status := range []order.Status{order.StatusCompleted, order.StatusCancelled} {
		go func(status order.Status) {
			<-start
			_, err := svc.UpdateStatus(ctx, value.ID, status)
			results <- err
		}(status)
	}
	close(start)
	successes, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, order.ErrInvalidStatusTransition):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes=%d, conflicts=%d", successes, conflicts)
	}
	history, err := svc.History(ctx, value.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 {
		t.Fatalf("history: %v", history)
	}
	final, err := svc.GetByID(ctx, value.ID)
	if err != nil {
		t.Fatal(err)
	}
	if history[2].Status != final.Status {
		t.Fatalf("history and status differ")
	}
}

func TestConcurrentOrders(t *testing.T) {
	const clients = 32
	ctx := context.Background()
	svc := service.NewOrderService(memory.NewOrderRepository())
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			value, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 2, Price: 10}}})
			if err != nil {
				t.Errorf("create: %v", err)
				return
			}
			got, err := svc.GetByID(ctx, value.ID)
			if err != nil || got.Status != order.StatusNew || got.TotalPrice != 20 {
				t.Errorf("get: %v, %v", got, err)
				return
			}
			if _, err := svc.List(ctx); err != nil {
				t.Errorf("list: %v", err)
			}
			if _, err := svc.UpdateStatus(ctx, value.ID, order.StatusProcessing); err != nil {
				t.Errorf("update: %v", err)
				return
			}
			history, err := svc.History(ctx, value.ID)
			if err != nil || len(history) != 2 || history[0].Status != order.StatusNew || history[1].Status != order.StatusProcessing {
				t.Errorf("history: %v, %v", history, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	values, err := svc.List(ctx)
	if err != nil || len(values) != clients {
		t.Fatalf("list: %d orders, %v", len(values), err)
	}
	ids := make(map[int64]bool, clients)
	for _, value := range values {
		if ids[value.ID] || value.ID <= 0 {
			t.Errorf("invalid or duplicate ID: %d", value.ID)
		}
		ids[value.ID] = true
		if value.Status != order.StatusProcessing || len(value.History) != 2 {
			t.Errorf("unexpected order: %v", value)
		}
	}
}
