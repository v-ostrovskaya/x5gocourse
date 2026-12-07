# Демонстрация на защите

1. Открыть README и схему `migrations/00001_create_orders.sql`. Показать три таблицы и внешние ключи.
2. В корне проекта выполнить `docker compose up --build -d`, затем `docker compose ps -a` и `docker compose logs migrate api`. Контейнер миграций должен завершиться с кодом 0.
3. Открыть http://localhost:8080/swagger/index.html. Выполнить GET /health.
4. POST /api/v1/orders с телом `{"items":[{"name":"Keyboard","quantity":2,"price":500000},{"name":"Mouse","quantity":1,"price":200000}]}`. Ожидается 201, total_price=1200000, status=new. Запомнить фактический id.
5. GET /api/v1/orders и GET /api/v1/orders/{id}. Показать сохранённые позиции.
6. PATCH /api/v1/orders/{id}/status с телом `{"status":"completed"}`: ожидается 409. Затем `{"status":"processing"}` и `{"status":"completed"}`: ожидается 200.
7. GET /api/v1/orders/{id}/history: ожидаются new, processing, completed.
8. `docker compose stop api` и `docker compose logs --tail=15 api`: показать graceful shutdown. `docker compose start api`, снова GET заказа и истории по тому же id: данные должны сохраниться.
9. Показать реальные результаты unit, API, интеграционных тестов и CI; не утверждать успешность до выполнения команд.

## Проверки на Windows CMD

```cmd
go mod tidy
set "TEST_DB_DSN=postgres://orders:orders_dev@localhost:5432/orders?sslmode=disable"
set "REQUIRE_DB_TESTS=1"
go test -count=1 -v ./...
go test -count=1 -race ./...
go vet ./...
go build ./...
```

Для `-race` на Windows нужен C-компилятор и CGO. Если недоступен, показать соответствующий запуск CI на Ubuntu. Интеграционные тесты создают и удаляют собственную временную схему; без TEST_DB_DSN они пропускаются.

## Что объяснить

- Почему SQL вместо памяти: долговечность данных и несколько экземпляров сервиса.
- Почему три таблицы: один заказ, несколько позиций и несколько событий истории.
- Почему транзакция: ни частичного заказа, ни изменения статуса без истории.
- Почему условный UPDATE: сравнение текущего статуса с ожидаемым выполняется атомарно в БД, включая разные процессы. При конфликте — 409.
- Почему context: отмена HTTP-запроса и дедлайн доходят до SQL.
- Почему graceful shutdown: новые запросы не принимаются, активные завершаются до SHUTDOWN_TIMEOUT (15 секунд по умолчанию), затем закрывается пул.
- Почему in-memory остался: тестовая реализация интерфейса, не рабочее хранилище.
- Docker и Compose — дополнительное расширение; JWT и gRPC не реализованы.
