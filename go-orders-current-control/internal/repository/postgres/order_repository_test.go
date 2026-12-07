package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/order"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
)

// Each test creates its own schema. No existing application tables are modified.
func testDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		if os.Getenv("REQUIRE_DB_TESTS") == "1" {
			t.Fatal("TEST_DB_DSN is required")
		}
		t.Skip("set TEST_DB_DSN to run PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := postgres.Open(ctx, dsn, 20, 10)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("orders_test_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	cfg.RuntimeParams["timezone"] = "UTC"
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	migration, err := os.ReadFile("../../../migrations/00001_create_orders.sql")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(migration), "-- +goose Down")
	if len(parts) != 2 {
		t.Fatal("migration must define Up and Down")
	}
	// Exercise both directions in the isolated schema.
	for _, statement := range []string{parts[0], parts[1], parts[0]} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("migration: %v", err)
		}
	}
	return db, schema
}

func TestPostgresLifecycleAndConcurrency(t *testing.T) {
	db, schema := testDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(db)
	svc := service.NewOrderService(repo)
	cfg, err := pgx.ParseConfig(os.Getenv("TEST_DB_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	cfg.RuntimeParams["timezone"] = "UTC"
	secondDB := stdlib.OpenDB(*cfg)
	defer secondDB.Close()
	other := service.NewOrderService(postgres.NewOrderRepository(secondDB))
	empty, err := svc.List(ctx)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty: %v %v", empty, err)
	}
	input := order.CreateOrderInput{Items: []order.Item{{Name: "Keyboard", Quantity: 2, Price: 100}, {Name: "Mouse", Quantity: 1, Price: 50}}}
	created, err := svc.Create(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if created.TotalPrice != 250 || len(created.History) != 1 {
		t.Fatalf("created: %+v", created)
	}
	persisted, err := other.GetByID(ctx, created.ID)
	if err != nil || persisted.TotalPrice != 250 || len(persisted.Items) != 2 || persisted.Items[1].Name != "Mouse" || len(persisted.History) != 1 || !persisted.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("persisted: %+v %v", persisted, err)
	}
	if _, err := svc.GetByID(ctx, -1); !errors.Is(err, order.ErrOrderNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := svc.UpdateStatus(ctx, created.ID, order.StatusCompleted); !errors.Is(err, order.ErrInvalidStatusTransition) {
		t.Fatalf("illegal: %v", err)
	}
	if _, err := svc.UpdateStatus(ctx, created.ID, order.StatusProcessing); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() { <-start; _, err := svc.UpdateStatus(ctx, created.ID, order.StatusCompleted); results <- err }()
	go func() { <-start; _, err := other.UpdateStatus(ctx, created.ID, order.StatusCancelled); results <- err }()
	close(start)
	success, conflict := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else if errors.Is(err, order.ErrInvalidStatusTransition) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("success=%d conflict=%d", success, conflict)
	}
	final, err := other.GetByID(ctx, created.ID)
	if err != nil || len(final.History) != 3 || final.History[2].Status != final.Status {
		t.Fatalf("final: %+v %v", final, err)
	}
	values, err := svc.List(ctx)
	if err != nil || len(values) != 1 {
		t.Fatalf("list: %+v %v", values, err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := repo.GetByID(cancelled, created.ID); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestPostgresRollback(t *testing.T) {
	db, _ := testDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(db)
	now := time.Now().UTC()
	// Bypass the service on purpose to force the second INSERT to fail in SQL.
	invalid := order.Order{TotalPrice: 10, Status: order.StatusNew, CreatedAt: now, Items: []order.Item{{Name: "valid", Quantity: 1, Price: 10}, {Name: "invalid", Quantity: 0, Price: 1}}}
	if _, err := repo.Create(ctx, invalid); err == nil {
		t.Fatal("expected create failure")
	}
	for _, table := range []string{"orders", "order_items", "order_status_history"} {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d %v", table, n, err)
		}
	}
	svc := service.NewOrderService(repo)
	created, err := svc.Create(ctx, order.CreateOrderInput{Items: []order.Item{{Name: "A", Quantity: 1, Price: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	// Fail the history insert after the orders UPDATE has already executed.
	if _, err := db.ExecContext(ctx, `ALTER TABLE order_status_history ADD CONSTRAINT test_reject_processing CHECK (status <> 'processing')`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateStatus(ctx, created.ID, order.StatusProcessing); err == nil {
		t.Fatal("expected update failure")
	}
	got, err := repo.GetByID(ctx, created.ID)
	if err != nil || got.Status != order.StatusNew || len(got.History) != 1 {
		t.Fatalf("partial write: %+v %v", got, err)
	}
}

func TestPostgresHTTPContract(t *testing.T) {
	db, _ := testDB(t)
	router := handler.NewRouter(service.NewOrderService(postgres.NewOrderRepository(db)), slog.New(slog.NewJSONHandler(io.Discard, nil)), 10*time.Second)
	request := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	request("GET", "/health", "", 200)
	request("GET", "/api/v1/orders", "", 200)
	request("POST", "/api/v1/orders", `{"items":[]}`, 400)
	request("POST", "/api/v1/orders", `{"items":[{"name":"bad\u0000name","quantity":1,"price":1}]}`, 400)
	w := request("POST", "/api/v1/orders", `{"items":[{"name":"Keyboard","quantity":2,"price":100}]}`, 201)
	var created order.Order
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.TotalPrice != 200 || created.ID <= 0 {
		t.Fatalf("create response: %s %v", w.Body.String(), err)
	}
	path := fmt.Sprintf("/api/v1/orders/%d", created.ID)
	request("GET", path, "", 200)
	request("GET", "/api/v1/orders/999999999", "", 404)
	request("PATCH", path+"/status", `{"status":"completed"}`, 409)
	request("PATCH", path+"/status", `{"status":"processing"}`, 200)
	request("PATCH", path+"/status", `{"status":"completed"}`, 200)
	w = request("GET", path+"/history", "", 200)
	var history []order.StatusChange
	if err := json.Unmarshal(w.Body.Bytes(), &history); err != nil || len(history) != 3 || history[2].Status != order.StatusCompleted {
		t.Fatalf("history: %s %v", w.Body.String(), err)
	}
	request("GET", "/api/v1/orders", "", 200)
}

func TestPostgresBlockedQueryDeadline(t *testing.T) {
	db, _ := testDB(t)
	db.SetMaxOpenConns(4)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	repo := postgres.NewOrderRepository(db)
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.ExecContext(ctx, "LOCK TABLE orders IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	queryCtx, stop := context.WithTimeout(ctx, 300*time.Millisecond)
	defer stop()
	if _, err := repo.List(queryCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked query: expected deadline exceeded, got %v", err)
	}
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	if values, err := repo.List(ctx); err != nil || len(values) != 0 {
		t.Fatalf("pool after cancellation: %v %v", values, err)
	}
}

func TestPostgresSchemaConstraints(t *testing.T) {
	db, _ := testDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var id int64
	if err := db.QueryRowContext(ctx, "INSERT INTO orders(total_price,status,created_at) VALUES (10,'new',now()) RETURNING id").Scan(&id); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, query, code string
		args              []any
	}{
		{"invalid total", "INSERT INTO orders(total_price,status,created_at) VALUES (0,'new',now())", "23514", nil},
		{"invalid status", "INSERT INTO orders(total_price,status,created_at) VALUES (10,'unknown',now())", "23514", nil},
		{"missing timestamp", "INSERT INTO orders(total_price,status,created_at) VALUES (10,'new',NULL)", "23502", nil},
		{"duplicate id", "INSERT INTO orders(id,total_price,status,created_at) VALUES ($1,10,'new',now())", "23505", []any{id}},
		{"orphan item", "INSERT INTO order_items(order_id,name,quantity,price) VALUES (-1,'A',1,10)", "23503", nil},
		{"zero quantity", "INSERT INTO order_items(order_id,name,quantity,price) VALUES ($1,'A',0,10)", "23514", []any{id}},
		{"negative price", "INSERT INTO order_items(order_id,name,quantity,price) VALUES ($1,'A',1,-1)", "23514", []any{id}},
		{"blank name", "INSERT INTO order_items(order_id,name,quantity,price) VALUES ($1,' ',1,10)", "23514", []any{id}},
		{"orphan history", "INSERT INTO order_status_history(order_id,status,changed_at) VALUES (-1,'new',now())", "23503", nil},
		{"invalid history status", "INSERT INTO order_status_history(order_id,status,changed_at) VALUES ($1,'unknown',now())", "23514", []any{id}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := db.ExecContext(ctx, tc.query, tc.args...)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != tc.code {
				t.Fatalf("want SQLSTATE %s, got %v", tc.code, err)
			}
		})
	}
}

func TestPostgresClosedPoolHTTPError(t *testing.T) {
	db, _ := testDB(t)
	router := handler.NewRouter(service.NewOrderService(postgres.NewOrderRepository(db)), slog.New(slog.NewJSONHandler(io.Discard, nil)), 10*time.Second)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/orders", nil))
	var body map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 500 || body["code"] != "INTERNAL_ERROR" || body["error"] != "internal server error" {
		t.Fatalf("database failure response: %d %s", w.Code, w.Body.String())
	}
}
