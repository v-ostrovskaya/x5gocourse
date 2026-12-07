package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"example.com/order-service/internal/order"
	_ "github.com/jackc/pgx/v5/stdlib"
)

type OrderRepository struct{ db *sql.DB }

var _ order.Repository = (*OrderRepository)(nil)

// Open prepares the connection pool and verifies the database is reachable.
func Open(ctx context.Context, dsn string, maxOpen, maxIdle int) (*sql.DB, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}

func NewOrderRepository(db *sql.DB) *OrderRepository { return &OrderRepository{db: db} }

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return order.Order{}, fmt.Errorf("begin create: %w", err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `INSERT INTO orders (total_price, status, created_at)
        VALUES ($1, $2, $3) RETURNING id, created_at`, value.TotalPrice, value.Status, value.CreatedAt).Scan(&value.ID, &value.CreatedAt)
	if err != nil {
		return order.Order{}, fmt.Errorf("insert order: %w", err)
	}
	for _, item := range value.Items {
		_, err = tx.ExecContext(ctx, `INSERT INTO order_items (order_id, name, quantity, price) VALUES ($1, $2, $3, $4)`, value.ID, item.Name, item.Quantity, item.Price)
		if err != nil {
			return order.Order{}, fmt.Errorf("insert item: %w", err)
		}
	}
	// Use the persisted timestamp (PostgreSQL has microsecond precision).
	value.CreatedAt = value.CreatedAt.UTC()
	value.History = []order.StatusChange{{Status: value.Status, ChangedAt: value.CreatedAt}}
	_, err = tx.ExecContext(ctx, `INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`, value.ID, value.Status, value.CreatedAt)
	if err != nil {
		return order.Order{}, fmt.Errorf("insert initial history: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return order.Order{}, fmt.Errorf("commit create: %w", err)
	}
	return value, nil
}

// Both child collections are read in one SQL statement: a consistent snapshot,
// no N+1 queries and no multiplication of item/history rows.
const selectOrder = `SELECT o.id, o.total_price, o.status, o.created_at,
    COALESCE((SELECT jsonb_agg(jsonb_build_object('name', i.name, 'quantity', i.quantity, 'price', i.price) ORDER BY i.id)
        FROM order_items i WHERE i.order_id = o.id), '[]'::jsonb),
    COALESCE((SELECT jsonb_agg(jsonb_build_object('status', h.status, 'changed_at', h.changed_at) ORDER BY h.id)
        FROM order_status_history h WHERE h.order_id = o.id), '[]'::jsonb)
    FROM orders o`

type scanner interface{ Scan(...any) error }

func scanOrder(row scanner) (order.Order, error) {
	var value order.Order
	var items, history []byte
	if err := row.Scan(&value.ID, &value.TotalPrice, &value.Status, &value.CreatedAt, &items, &history); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return order.Order{}, order.ErrOrderNotFound
		}
		return order.Order{}, fmt.Errorf("scan order: %w", err)
	}
	if err := json.Unmarshal(items, &value.Items); err != nil {
		return order.Order{}, fmt.Errorf("decode items: %w", err)
	}
	if err := json.Unmarshal(history, &value.History); err != nil {
		return order.Order{}, fmt.Errorf("decode history: %w", err)
	}
	value.CreatedAt = value.CreatedAt.UTC()
	for i := range value.History {
		value.History[i].ChangedAt = value.History[i].ChangedAt.UTC()
	}
	return value, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	return scanOrder(r.db.QueryRowContext(ctx, selectOrder+` WHERE o.id = $1`, id))
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	rows, err := r.db.QueryContext(ctx, selectOrder+` ORDER BY o.id`)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()
	values := make([]order.Order, 0)
	for rows.Next() {
		value, err := scanOrder(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders: %w", err)
	}
	return values, nil
}

// The conditional UPDATE atomically checks the previous status in PostgreSQL.
// A concurrent update from another process cannot silently overwrite it.
func (r *OrderRepository) Update(ctx context.Context, value order.Order, expected order.Status) (order.Order, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return order.Order{}, fmt.Errorf("begin status update: %w", err)
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE orders SET status = $1 WHERE id = $2 AND status = $3`, value.Status, value.ID, expected)
	if err != nil {
		return order.Order{}, fmt.Errorf("update status: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return order.Order{}, err
	}
	if n == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE id = $1)`, value.ID).Scan(&exists); err != nil {
			return order.Order{}, err
		}
		if !exists {
			return order.Order{}, order.ErrOrderNotFound
		}
		return order.Order{}, order.ErrInvalidStatusTransition
	}
	if len(value.History) == 0 {
		return order.Order{}, errors.New("status history is missing")
	}
	change := value.History[len(value.History)-1]
	_, err = tx.ExecContext(ctx, `INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`, value.ID, value.Status, change.ChangedAt)
	if err != nil {
		return order.Order{}, fmt.Errorf("insert history: %w", err)
	}
	// Read back within the transaction to return exactly the persisted data.
	updated, err := scanOrder(tx.QueryRowContext(ctx, selectOrder+` WHERE o.id = $1`, value.ID))
	if err != nil {
		return order.Order{}, err
	}
	if err = tx.Commit(); err != nil {
		return order.Order{}, fmt.Errorf("commit status update: %w", err)
	}
	return updated, nil
}
