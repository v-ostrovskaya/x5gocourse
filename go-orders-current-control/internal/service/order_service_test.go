package service_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"example.com/order-service/internal/order"
	"example.com/order-service/internal/service"
	"github.com/stretchr/testify/require"
)

type fakeRepository struct {
	orders    []order.Order
	err       error
	updateErr error
}

func (r *fakeRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	if r.err != nil {
		return order.Order{}, r.err
	}
	value.ID = int64(len(r.orders) + 1)
	r.orders = append(r.orders, value)
	return value, nil
}

func (r *fakeRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	if r.err != nil {
		return order.Order{}, r.err
	}
	for _, value := range r.orders {
		if value.ID == id {
			return value, nil
		}
	}
	return order.Order{}, order.ErrOrderNotFound
}

func (r *fakeRepository) List(_ context.Context) ([]order.Order, error) {
	return r.orders, r.err
}

func (r *fakeRepository) Update(_ context.Context, value order.Order, expected order.Status) (order.Order, error) {
	if r.updateErr != nil {
		return order.Order{}, r.updateErr
	}
	for i, current := range r.orders {
		if current.ID == value.ID {
			if current.Status != expected {
				return order.Order{}, order.ErrInvalidStatusTransition
			}
			r.orders[i] = value
			return value, nil
		}
	}
	return order.Order{}, order.ErrOrderNotFound
}

var _ order.Repository = (*fakeRepository)(nil)

func TestCreate(t *testing.T) {
	cases := []struct {
		name    string
		items   []order.Item
		total   int64
		wantErr error
	}{
		{"single item", []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}}, 500000, nil},
		{"total", []order.Item{{Name: "Keyboard", Quantity: 2, Price: 500000}, {Name: "Mouse", Quantity: 3, Price: 100000}}, 1300000, nil},
		{"empty", nil, 0, order.ErrInvalidOrder},
		{"empty name", []order.Item{{Name: "", Quantity: 1, Price: 10}}, 0, order.ErrInvalidOrder},
		{"blank name", []order.Item{{Name: "  ", Quantity: 1, Price: 10}}, 0, order.ErrInvalidOrder},
		{"NUL in name", []order.Item{{Name: "bad\x00name", Quantity: 1, Price: 10}}, 0, order.ErrInvalidOrder},
		{"zero quantity", []order.Item{{Name: "A", Quantity: 0, Price: 10}}, 0, order.ErrInvalidOrder},
		{"negative quantity", []order.Item{{Name: "A", Quantity: -1, Price: 10}}, 0, order.ErrInvalidOrder},
		{"zero price", []order.Item{{Name: "A", Quantity: 1, Price: 0}}, 0, order.ErrInvalidOrder},
		{"negative price", []order.Item{{Name: "A", Quantity: 1, Price: -10}}, 0, order.ErrInvalidOrder},
		{"overflow", []order.Item{{Name: "A", Quantity: 2, Price: math.MaxInt64}}, 0, order.ErrInvalidOrder},
		{"sum overflow", []order.Item{{Name: "A", Quantity: 1, Price: math.MaxInt64}, {Name: "B", Quantity: 1, Price: 1}}, 0, order.ErrInvalidOrder},
		{"max total", []order.Item{{Name: "A", Quantity: 1, Price: math.MaxInt64}}, math.MaxInt64, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{}
			svc := service.NewOrderService(repo)
			value, err := svc.Create(context.Background(), order.CreateOrderInput{Items: tc.items})
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Empty(t, repo.orders)
				return
			}
			require.NoError(t, err)
			require.Equal(t, int64(1), value.ID)
			require.Equal(t, tc.items, value.Items)
			require.Equal(t, tc.total, value.TotalPrice)
			require.Equal(t, order.StatusNew, value.Status)
			require.False(t, value.CreatedAt.IsZero())
			require.Equal(t, []order.StatusChange{{Status: order.StatusNew, ChangedAt: value.CreatedAt}}, value.History)
			require.Equal(t, []order.Order{value}, repo.orders)
		})
	}
}

func TestGetByID(t *testing.T) {
	value := order.Order{ID: 1, Status: order.StatusNew}
	svc := service.NewOrderService(&fakeRepository{orders: []order.Order{value}})
	cases := []struct {
		name    string
		id      int64
		wantErr error
	}{{"existing", 1, nil}, {"missing", 2, order.ErrOrderNotFound}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := svc.GetByID(context.Background(), tc.id)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, value, got)
		})
	}
}

func TestList(t *testing.T) {
	for _, tc := range []struct {
		name   string
		orders []order.Order
	}{
		{"empty", []order.Order{}}, {"multiple", []order.Order{{ID: 1}, {ID: 2}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewOrderService(&fakeRepository{orders: tc.orders})
			got, err := svc.List(context.Background())
			require.NoError(t, err)
			require.Equal(t, tc.orders, got)
		})
	}
}

func TestUpdateStatus(t *testing.T) {
	statuses := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled}
	allowed := map[[2]order.Status]bool{
		{order.StatusNew, order.StatusProcessing}:       true,
		{order.StatusNew, order.StatusCancelled}:        true,
		{order.StatusProcessing, order.StatusCompleted}: true,
		{order.StatusProcessing, order.StatusCancelled}: true,
	}
	for _, from := range statuses {
		for _, to := range statuses {
			t.Run(string(from)+"_to_"+string(to), func(t *testing.T) {
				now := time.Now().UTC()
				initial := order.Order{ID: 1, Status: from, History: []order.StatusChange{{Status: from, ChangedAt: now}}}
				repo := &fakeRepository{orders: []order.Order{initial}}
				svc := service.NewOrderService(repo)
				got, err := svc.UpdateStatus(context.Background(), 1, to)
				if !allowed[[2]order.Status{from, to}] {
					require.ErrorIs(t, err, order.ErrInvalidStatusTransition)
					require.Equal(t, initial, repo.orders[0])
					return
				}
				require.NoError(t, err)
				require.Equal(t, to, got.Status)
				require.Len(t, got.History, 2)
				require.Equal(t, initial.History[0], got.History[0])
				require.Equal(t, to, got.History[1].Status)
				require.False(t, got.History[1].ChangedAt.Before(now))
				require.Equal(t, got, repo.orders[0])
			})
		}
	}
}

func TestUpdateStatusErrors(t *testing.T) {
	cases := []struct {
		name    string
		id      int64
		status  order.Status
		wantErr error
	}{
		{"unknown", 1, "unknown", order.ErrInvalidStatus}, {"empty", 1, "", order.ErrInvalidStatus}, {"missing", 2, order.StatusProcessing, order.ErrOrderNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := service.NewOrderService(&fakeRepository{orders: []order.Order{{ID: 1, Status: order.StatusNew}}})
			_, err := svc.UpdateStatus(context.Background(), tc.id, tc.status)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

func TestHistory(t *testing.T) {
	ctx := context.Background()
	svc := service.NewOrderService(&fakeRepository{})
	value, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 10}}})
	require.NoError(t, err)
	for _, status := range []order.Status{order.StatusProcessing, order.StatusCompleted} {
		_, err = svc.UpdateStatus(ctx, value.ID, status)
		require.NoError(t, err)
	}
	history, err := svc.History(ctx, value.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	for i, status := range []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted} {
		require.Equal(t, status, history[i].Status)
		if i > 0 {
			require.False(t, history[i].ChangedAt.Before(history[i-1].ChangedAt))
		}
	}
	_, err = svc.History(ctx, 999)
	require.ErrorIs(t, err, order.ErrOrderNotFound)
}

func TestHistorySort(t *testing.T) {
	now := time.Now().UTC()
	first := order.StatusChange{Status: order.StatusNew, ChangedAt: now}
	last := order.StatusChange{Status: order.StatusProcessing, ChangedAt: now.Add(time.Second)}
	repo := &fakeRepository{orders: []order.Order{{ID: 1, History: []order.StatusChange{last, first}}}}
	history, err := service.NewOrderService(repo).History(context.Background(), 1)
	require.NoError(t, err)
	require.Equal(t, []order.StatusChange{first, last}, history)
	require.Equal(t, []order.StatusChange{last, first}, repo.orders[0].History)
}

func TestRepositoryErrors(t *testing.T) {
	failure := errors.New("repository failure")
	svc := service.NewOrderService(&fakeRepository{err: failure})
	ctx := context.Background()
	_, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 10}}})
	require.ErrorIs(t, err, failure)
	_, err = svc.GetByID(ctx, 1)
	require.ErrorIs(t, err, failure)
	_, err = svc.List(ctx)
	require.ErrorIs(t, err, failure)
	_, err = svc.UpdateStatus(ctx, 1, order.StatusProcessing)
	require.ErrorIs(t, err, failure)
	_, err = svc.History(ctx, 1)
	require.ErrorIs(t, err, failure)
}

func TestUpdateStatusChronologicalTime(t *testing.T) {
	future := time.Now().UTC().Add(time.Hour)
	repo := &fakeRepository{orders: []order.Order{{ID: 1, Status: order.StatusNew, History: []order.StatusChange{{Status: order.StatusNew, ChangedAt: future}}}}}
	value, err := service.NewOrderService(repo).UpdateStatus(context.Background(), 1, order.StatusProcessing)
	require.NoError(t, err)
	require.Equal(t, future, value.History[1].ChangedAt)
}

func TestUpdateRepositoryError(t *testing.T) {
	failure := errors.New("update failure")
	initial := order.Order{ID: 1, Status: order.StatusNew}
	repo := &fakeRepository{orders: []order.Order{initial}, updateErr: failure}
	_, err := service.NewOrderService(repo).UpdateStatus(context.Background(), 1, order.StatusProcessing)
	require.ErrorIs(t, err, failure)
	require.Equal(t, initial, repo.orders[0])
}
