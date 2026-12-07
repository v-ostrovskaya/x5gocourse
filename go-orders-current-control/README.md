# Сервис заказов

[![Go checks](https://github.com/v-ostrovskaya/x5gocourse/actions/workflows/ci.yml/badge.svg?branch=orders-current-control)](https://github.com/v-ostrovskaya/x5gocourse/actions/workflows/ci.yml?query=branch%3Aorders-current-control)

Итоговый проект курса «Разработка на Go» от X5 Tech. REST API для создания заказов, получения списка и отдельных заказов, изменения статусов и просмотра истории. Данные хранятся в PostgreSQL и сохраняются после перезапуска приложения.

## Запуск

Все команды выполняются из каталога `go-orders-current-control`.

### Docker Compose

Требуется Docker с поддержкой `docker compose`.

```bash
cp .env.example .env
```

В Windows CMD вместо этой команды используется `copy .env.example .env`.

```bash
docker compose up --build -d
docker compose ps -a
docker compose logs migrate api
```

Compose запускает PostgreSQL 16, ожидает готовности базы, применяет миграции goose и запускает API. Контейнер `migrate` должен завершиться с кодом 0. Сервер доступен на порту 8080.

Для остановки используется `docker compose down`. Данные сохраняются в томе `pgdata`. Команда `docker compose down -v` удаляет локальные данные.

### Запуск без контейнера API

Требуется Go 1.26 или новее и доступный PostgreSQL. Сам модуль приложения требует Go 1.25, инструмент миграций goose 3.30.2 требует Go 1.26.

```bash
go mod download
go install github.com/pressly/goose/v3/cmd/goose@v3.30.2
export DB_DSN='postgres://orders:orders_dev@localhost:5432/orders?sslmode=disable'
goose -dir migrations postgres "$DB_DSN" up
go run ./cmd/api
```

В Windows CMD последние три команды выглядят так:

```cmd
set "DB_DSN=postgres://orders:orders_dev@localhost:5432/orders?sslmode=disable"
goose -dir migrations postgres "%DB_DSN%" up
go run ./cmd/api
```

Если `goose` не найден, добавьте каталог `go/bin` пользователя в PATH. База и пользователь должны существовать до применения миграций. При наличии Docker можно запустить только базу командой `docker compose up -d postgres`. Пример DSN предназначен для локальной разработки.

[Health](http://localhost:8080/health) · [Swagger UI](http://localhost:8080/swagger/index.html) · [Swagger JSON](http://localhost:8080/swagger/doc.json)

## API

| Метод | Маршрут | Назначение | HTTP |
|---|---|---|---|
| GET | `/health` | Проверка доступности | 200 |
| POST | `/api/v1/orders` | Создание заказа | 201 |
| GET | `/api/v1/orders` | Список заказов | 200 |
| GET | `/api/v1/orders/{id}` | Получение заказа | 200 |
| PATCH | `/api/v1/orders/{id}/status` | Изменение статуса | 200 |
| GET | `/api/v1/orders/{id}/history` | История статусов | 200 |

Пример запросов для Bash или Git Bash:

```bash
curl -X POST http://localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":2,"price":500000}]}'
curl http://localhost:8080/api/v1/orders
curl http://localhost:8080/api/v1/orders/1
curl -X PATCH http://localhost:8080/api/v1/orders/1/status \
  -H 'Content-Type: application/json' -d '{"status":"processing"}'
curl http://localhost:8080/api/v1/orders/1/history
```

Вместо `1` используйте идентификатор из ответа на создание заказа. Итоговая стоимость в примере составляет 1000000 минимальных денежных единиц. Запросы также можно выполнять через Swagger UI.

### Бизнес логика

Заказ содержит хотя бы одну позицию. Название товара не может быть пустым, состоять только из пробелов или содержать U+0000. Количество и цена положительны. Цена хранится целым числом в минимальных денежных единицах. Итоговая стоимость равна сумме `price * quantity`. Переполнение `int64` проверяется до сохранения заказа.

Начальный статус `new`. Допустимы переходы из `new` в `processing` или `cancelled`, из `processing` в `completed` или `cancelled`. Повторный переход в текущий статус запрещён. Статусы `completed` и `cancelled` конечные. История содержит начальный статус и все успешные изменения с временем в UTC.

```mermaid
stateDiagram-v2
    [*] --> new
    new --> processing
    new --> cancelled
    processing --> completed
    processing --> cancelled
    completed --> [*]
    cancelled --> [*]
```

### Ошибки

```json
{"error":"status transition is not allowed","code":"INVALID_STATUS_TRANSITION"}
```

| HTTP | Причина |
|---|---|
| 400 | Некорректный JSON, ID, заказ или статус |
| 404 | Заказ или маршрут не найден |
| 405 | Метод не поддерживается |
| 409 | Недопустимый переход статуса |
| 413 | Размер тела запроса больше 1 МиБ |
| 500 | Внутренняя ошибка |

Принимается один JSON объект без неизвестных полей. Внутренние ошибки БД не раскрываются клиенту.

## Архитектура

```mermaid
flowchart LR
    C[HTTP client] --> H[chi / handler]
    H --> S[service]
    S --> R[repository interface]
    R --> P[PostgreSQL repository]
    P --> DB[(PostgreSQL)]
    R -. unit/API tests .-> M[in-memory repository]
```

| Каталог | Назначение |
|---|---|
| `cmd/api` | Запуск, конфигурация и остановка сервера |
| `internal/handler` | HTTP обработчики и middleware |
| `internal/order` | Модели, ошибки и интерфейс репозитория |
| `internal/service` | Бизнес логика и модульные тесты |
| `internal/repository/postgres` | Работа с PostgreSQL и интеграционные тесты |
| `internal/repository/memory` | Хранилище для тестов |
| `migrations` | Миграции схемы БД |
| `docs` | Swagger и его тесты |

Зависимости передаются через конструкторы. Интерфейс репозитория позволяет тестировать бизнес логику независимо от PostgreSQL. Рабочая конфигурация использует `database/sql` и драйвер pgx.

## База данных

```mermaid
erDiagram
    orders ||--o{ order_items : contains
    orders ||--o{ order_status_history : records
    orders {
        bigint id PK
        bigint total_price
        text status
        timestamptz created_at
    }
    order_items {
        bigint id PK
        bigint order_id FK
        text name
        bigint quantity
        bigint price
    }
    order_status_history {
        bigint id PK
        bigint order_id FK
        text status
        timestamptz changed_at
    }
```

Схема содержит первичные и внешние ключи, ограничения `NOT NULL` и `CHECK`, индексы по `order_id` и `id` для позиций и истории. Непустой состав заказа и начальная история обеспечиваются сервисным слоем и транзакцией создания.

Миграции хранятся в `migrations`. `goose up` применяет схему, `goose down` откатывает последнюю миграцию. Откат текущей миграции удаляет таблицы, поэтому проверка выполняется только на тестовой БД.

### Транзакции и конкурентность

Создание заказа, его позиций и начального статуса происходит в одной транзакции. При смене статуса обновление заказа и добавление записи истории также выполняются атомарно.

```mermaid
sequenceDiagram
    participant H as Handler
    participant S as Service
    participant R as SQL repository
    participant DB as PostgreSQL
    H->>S: Create(ctx, items)
    S->>S: Validate and calculate total
    S->>R: Create(ctx, order)
    R->>DB: BEGIN
    R->>DB: INSERT orders
    R->>DB: INSERT order_items
    R->>DB: INSERT order_status_history
    alt success
        R->>DB: COMMIT
        R-->>S: Persisted order
        S-->>H: Order
    else SQL error
        R->>DB: ROLLBACK
        R-->>S: Error
        S-->>H: Error
    end
```

Условие `WHERE id = $2 AND status = $3` в SQL UPDATE защищает от перезаписи статуса при конкурентных запросах. При конфликте возвращается 409. Все SQL параметры передаются отдельно от текста запроса. Заказ, позиции и история читаются одним SQL запросом, что обеспечивает согласованный снимок данных и исключает проблему N+1 запросов.

## Конфигурация

| Переменная | По умолчанию | Назначение |
|---|---|---|
| `DB_DSN` | обязательная | Строка подключения к БД |
| `HTTP_ADDR` | `:8080` | Адрес сервера |
| `DB_MAX_OPEN_CONNS` | `20` | Открытые соединения, от 1 до 200 |
| `DB_MAX_IDLE_CONNS` | `min(10, DB_MAX_OPEN_CONNS)` | Простаивающие соединения |
| `DB_STARTUP_TIMEOUT` | `5s` | Таймаут подключения, максимум 60s |
| `REQUEST_TIMEOUT` | `10s` | Дедлайн запроса, максимум 60s |
| `SHUTDOWN_TIMEOUT` | `15s` | Таймаут остановки, максимум 120s |

Допустимые значения проверяются при запуске. Таймауты положительны, `SHUTDOWN_TIMEOUT` не меньше `REQUEST_TIMEOUT`. Количество простаивающих соединений находится между 0 и лимитом открытых.

Compose использует `.env` и формирует DSN из параметров PostgreSQL. Внешние порты задаются через `POSTGRES_PORT` и `HTTP_PORT`. При прямом запуске Go переменные передаются через окружение, `.env` автоматически не загружается. При изменении пароля согласуйте DSN и параметры базы, специальные символы в DSN должны быть URL кодированы. Пример конфигурации находится в `.env.example`.

## Надёжность

При запуске выполняется `PingContext`. Контекст HTTP запроса передаётся через service и repository в SQL. Дедлайн ограничивает время выполнения операций. При SIGINT или SIGTERM сервер прекращает принимать новые запросы, ожидает завершения активных в пределах `SHUTDOWN_TIMEOUT` и закрывает пул соединений. Для остановки контейнера используется `docker compose stop api`.

Логи в JSON формируются через `log/slog` и содержат `method`, `path`, `status`, `duration`, `request_id`. Recovery перехватывает паники и возвращает безопасный HTTP 500, если отправка ответа ещё не началась. Иначе ответ прерывается.

## Тестирование

```bash
go mod verify
go build ./...
go test -count=1 -v ./...
go test ./internal/service/... -cover
go vet ./...
go test -race ./...
```

| Тип | Сценарии |
|---|---|
| Unit | Валидация, расчёт стоимости, переходы статусов, история, ошибки, конфигурация |
| API | Маршруты, HTTP коды, JSON, Swagger, middleware, дедлайны |
| Integration | PostgreSQL, миграции, ограничения схемы, транзакции, rollback, конкурентность, отмена заблокированного запроса, ошибки БД, HTTP API с реальной БД |
| Lifecycle | Корректная остановка при активном запросе |

Интеграционные тесты требуют PostgreSQL и используют временные SQL схемы. Для запуска на локальной тестовой БД в Bash:

```bash
export TEST_DB_DSN='postgres://orders:orders_dev@localhost:5432/orders?sslmode=disable'
export REQUIRE_DB_TESTS=1
go test -count=1 -v ./internal/repository/postgres
```

В Windows CMD:

```cmd
set "TEST_DB_DSN=postgres://orders:orders_dev@localhost:5432/orders?sslmode=disable"
set "REQUIRE_DB_TESTS=1"
verify.cmd
```

Без `TEST_DB_DSN` интеграционные тесты пропускаются. При `REQUIRE_DB_TESTS=1` отсутствие DSN считается ошибкой. `verify.cmd race` дополнительно запускает race detector. Для него в Windows может потребоваться компилятор C.

Дополнительный аудит зависимостей: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`.

### GitHub Actions

Workflow в `../.github/workflows/ci.yml` выполняет сборку, `go vet`, тесты с PostgreSQL, race detector, проверку покрытия service не ниже 80%, миграции up/down/up и запуск Docker Compose. Проверяются доступность API, остановка сервера и сохранение заказа после перезапуска.

### Результаты

Для базовой итоговой версии `a42d92d` локально на Windows с Go 1.27.2 успешно выполнены компиляция, проверка модулей, unit и API тесты, `go vet`. Покрытие service составило **100%**. Локальные интеграционные тесты были пропущены из-за отсутствия `TEST_DB_DSN`.

Первый запуск GitHub Actions для этого коммита завершился со статусом Success за 4 минуты 50 секунд. Новые проверки конфигурации и PostgreSQL требуют повторного запуска CI. Актуальный статус доступен по ссылке в начале документа.

## Ограничения

Сервис предназначен для учебного запуска. `/health` проверяет доступность HTTP процесса, а не готовность БД. JWT и gRPC не реализованы. Docker Compose реализован как дополнительное задание. Для публичного развёртывания нужны аутентификация, TLS, управление секретами, аудит зависимостей и ограничение объёма списка заказов.

[Сценарий демонстрации](DEMO.md) · [Обновление Swagger](docs/README.md)
