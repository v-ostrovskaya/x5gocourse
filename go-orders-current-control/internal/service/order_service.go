package service

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"example.com/order-service/internal/order"
)

type OrderService struct {
	repository order.Repository
}

func NewOrderService(repository order.Repository) *OrderService {
	return &OrderService{repository: repository}
}

func (s *OrderService) Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error) {
	if len(input.Items) == 0 {
		return order.Order{}, order.ErrInvalidOrder
	}
	var total int64
	for _, item := range input.Items {
		if strings.TrimSpace(item.Name) == "" || strings.ContainsRune(item.Name, 0) || item.Quantity <= 0 || item.Price <= 0 {
			return order.Order{}, order.ErrInvalidOrder
		}
		if item.Price > (math.MaxInt64-total)/int64(item.Quantity) {
			return order.Order{}, order.ErrInvalidOrder
		}
		total += item.Price * int64(item.Quantity)
	}
	now := time.Now().UTC()
	value := order.Order{
		Items: append([]order.Item(nil), input.Items...), TotalPrice: total,
		Status: order.StatusNew, CreatedAt: now,
		History: []order.StatusChange{{Status: order.StatusNew, ChangedAt: now}},
	}
	return s.repository.Create(ctx, value)
}

func (s *OrderService) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return s.repository.GetByID(ctx, id)
}

func (s *OrderService) List(ctx context.Context) ([]order.Order, error) {
	return s.repository.List(ctx)
}

func (s *OrderService) UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error) {
	switch status {
	case order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled:
	default:
		return order.Order{}, order.ErrInvalidStatus
	}
	value, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return order.Order{}, err
	}
	allowed := (value.Status == order.StatusNew && (status == order.StatusProcessing || status == order.StatusCancelled)) ||
		(value.Status == order.StatusProcessing && (status == order.StatusCompleted || status == order.StatusCancelled))
	if !allowed {
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	now := time.Now().UTC()
	if n := len(value.History); n > 0 && now.Before(value.History[n-1].ChangedAt) {
		now = value.History[n-1].ChangedAt
	}
	expected := value.Status
	value.Status = status
	value.History = append(append([]order.StatusChange(nil), value.History...), order.StatusChange{Status: status, ChangedAt: now})
	return s.repository.Update(ctx, value, expected)
}

func (s *OrderService) History(ctx context.Context, id int64) ([]order.StatusChange, error) {
	value, err := s.repository.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	history := append([]order.StatusChange{}, value.History...)
	sort.SliceStable(history, func(i, j int) bool { return history[i].ChangedAt.Before(history[j].ChangedAt) })
	return history, nil
}
