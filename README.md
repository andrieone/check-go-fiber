# Order & Stock Management API

A REST API for placing and cancelling orders while keeping product stock correct, even when many customers order the same product at the same time.

Built with **Go 1.25**, **Fiber v2**, **PostgreSQL** and **pgx**.

## Contents

- [Quick start](#quick-start)
- [API](#api)
- [How stock stays correct](#how-stock-stays-correct)
- [Database schema](#database-schema)
- [Tests](#tests)
- [Project structure](#project-structure)
- [Design decisions and trade-offs](#design-decisions-and-trade-offs)

## Quick start

On startup the API runs any migrations that haven't been applied yet and seeds **2 users** and **5 products**, so it's ready to test right away.

### Option A: Docker (one command)

Requires Docker Desktop.

```bash
docker compose up --build
```

- API: http://localhost:8080 (check http://localhost:8080/health)
- PostgreSQL: `localhost:5433`, user `postgres`, password `postgres`, database `order_stock`

Port 5433 avoids a clash with a PostgreSQL already running locally on 5432. To start over with fresh data, run `docker compose down -v`.

### Option B: Run locally

Requires Go 1.25+ and PostgreSQL 14+.

1. Create the database:
   ```bash
   psql -U postgres -c "CREATE DATABASE order_stock"
   ```
2. Configure the connection. The defaults match a local PostgreSQL with user `postgres` and no password. To change them, copy `.env.example` to `.env` and edit it:
   ```env
   PORT=8080
   DATABASE_URL=postgres://postgres:@localhost:5432/order_stock?sslmode=disable
   ```
3. Run the API:
   ```bash
   go run ./cmd/server
   ```

### Try it

```bash
curl http://localhost:8080/api/products

curl -X POST http://localhost:8080/api/orders \
  -H "Content-Type: application/json" \
  -d '{"user_id": 1, "items": [{"product_id": 1, "quantity": 3}]}'
```

All requests, including the error cases, are also in the **Postman collection**: [`docs/postman_collection.json`](docs/postman_collection.json).

## API

Base URL: `http://localhost:8080`

| Method | Path | Description |
|---|---|---|
| `GET` | `/health` | Health check (also pings the database) |
| `GET` | `/api/users` | List users (for the "active user" dropdown) |
| `GET` | `/api/products` | List products |
| `POST` | `/api/products` | Create a product |
| `GET` | `/api/products/:id` | Product detail |
| `PUT` | `/api/products/:id` | Update a product's name, price and stock |
| `PATCH` | `/api/products/:id/stock` | Restock: add (or remove) stock atomically |
| `GET` | `/api/orders` | List orders, newest first. Optional filters: `?user_id=1&status=COMPLETED` |
| `POST` | `/api/orders` | Create an order (deducts stock) |
| `GET` | `/api/orders/:id` | Order detail with items |
| `POST` | `/api/orders/:id/cancel` | Cancel an order (returns stock, once) |

Prices are whole rupiah (integers). Successful responses are wrapped in `{"data": ...}`.

### Products

```http
POST /api/products
{ "name": "Sambal Matah 150g", "price": 30000, "stock": 12 }
```
`PUT /api/products/:id` takes the same body. All three fields are required. `price` and `stock` must be 0 or more.

```http
PATCH /api/products/:id/stock
{ "delta": 10 }
```
`delta` is added to the current stock. A negative value removes stock, for example damaged goods, and is rejected with `409` if stock would drop below 0. Prefer this over `PUT` for restocking: it adds to the current value in the database, so two concurrent restocks never overwrite each other.

### Create an order

```http
POST /api/orders
{
  "user_id": 1,
  "items": [
    { "product_id": 1, "quantity": 3 },
    { "product_id": 5, "quantity": 1 }
  ]
}
```

`201 Created`:
```json
{
  "data": {
    "id": 1,
    "user_id": 1,
    "user_name": "Budi Santoso",
    "status": "COMPLETED",
    "total_amount": 320000,
    "total_items": 4,
    "created_at": "2026-12-14T12:46:34.561973+08:00",
    "cancelled_at": null,
    "items": [
      { "id": 1, "product_id": 1, "product_name": "Kopi Bali Kintamani 250g", "quantity": 3, "unit_price": 85000, "subtotal": 255000 },
      { "id": 2, "product_id": 5, "product_name": "Kacang Mete Panggang 200g", "quantity": 1, "unit_price": 65000, "subtotal": 65000 }
    ]
  }
}
```

- An order can have up to 50 lines, each with a quantity from 1 to 10,000.
- If the same product appears twice, its quantities are added together.
- Prices are always taken from the database at the time of purchase. A client can't send its own price.

### Errors

Every error has the same shape. `code` is stable and meant for code; `message` is meant for people and can be shown in the UI as-is.

```json
{
  "error": {
    "code": "INSUFFICIENT_STOCK",
    "message": "Insufficient stock for Kacang Mete Panggang 200g (available 1, requested 5)",
    "details": [
      { "product_id": 5, "product_name": "Kacang Mete Panggang 200g", "requested": 5, "available": 1 }
    ]
  }
}
```

| Status | Code | When |
|---|---|---|
| 400 | `VALIDATION_ERROR` | Invalid fields. `details` lists **every** invalid field, e.g. `{"price": "must be 0 or more"}` |
| 400 | `INVALID_BODY` | Body is not valid JSON, or a field has the wrong type |
| 400 | `INVALID_ID` | `:id` is not a positive integer |
| 404 | `USER_NOT_FOUND`, `PRODUCT_NOT_FOUND`, `ORDER_NOT_FOUND` | The record doesn't exist |
| 409 | `INSUFFICIENT_STOCK` | Not enough stock for one or more items. `details` lists them |
| 409 | `ORDER_ALREADY_CANCELLED` | The order was already cancelled; nothing was changed |
| 500 | `INTERNAL_ERROR` | Unexpected error. Details are logged on the server, never returned |

## How stock stays correct

| Rule | Example | How |
|---|---|---|
| Creating an order deducts stock | 10, order 3 → **7** | Deducted inside the same transaction that saves the order |
| Insufficient stock fails and deducts nothing | 2 available, order 5 → **fails, stays 2** | Every item is checked before anything changes; any error rolls back the whole transaction |
| Cancelling returns stock | 7, cancel order of 3 → **10** | Status change and stock return happen in one transaction |
| Cancelling twice returns stock once | Second cancel → **409**, stock stays 10 | A conditional `UPDATE` (below) |

### Concurrent orders: no overselling

Creating an order runs in one transaction ([`order_service.go`](internal/service/order_service.go)):

```sql
SELECT ... FROM products WHERE id = ANY($1) ORDER BY id FOR UPDATE;  -- 1. lock
-- 2. check stock for every item (in Go)
UPDATE products SET stock = stock - $2 WHERE id = $1;                 -- 3. deduct
INSERT INTO orders ...; INSERT INTO order_items ...;                  -- 4. save
COMMIT;
```

`FOR UPDATE` locks the product rows. If 30 customers buy the last 10 items at once, the first transaction holds the lock and the others **wait**. Each one then reads the stock **after** the previous one committed, so exactly 10 succeed and 20 get `409`. Without the lock, every transaction could read "10 in stock" and all 30 would succeed.

`CHECK (stock >= 0)` on the table is a second line of defence. Even if a code path forgot the lock, the database refuses to store negative stock.

### No deadlocks

Order A for products [1, 2] and order B for [2, 1] could each lock one product and wait for the other forever. To prevent this, **every transaction locks products in ascending ID order**: product IDs are sorted in Go and the query uses `ORDER BY id`. Cancellation locks the same way before returning stock, so a cancel and a new order can't deadlock each other either.

### Idempotent cancellation

```sql
UPDATE orders SET status = 'CANCELLED', cancelled_at = now()
WHERE id = $1 AND status = 'COMPLETED';
```

The check and the change are **one statement**. The `UPDATE` locks the order row, so concurrent cancels of the same order run one at a time. Only the first one matches `status = 'COMPLETED'` and affects 1 row; the others affect 0 rows and get `409 ORDER_ALREADY_CANCELLED` **without touching stock**. Stock is returned only when this statement actually changed the order.

The naive version, which `SELECT`s the status and then `UPDATE`s it, has a gap: two requests can both read "COMPLETED" and both return the stock.

These guarantees are covered by the integration tests, including 30 concurrent buyers, 20 concurrent cancels of the same order, and a mix of orders and cancels in opposite product order ([`concurrency_test.go`](internal/integration/concurrency_test.go)).

## Database schema

Defined in plain SQL migrations: [`internal/database/migrations/`](internal/database/migrations/).

```
users        id, name, email (unique), created_at
products     id, name, price, stock CHECK (stock >= 0), created_at, updated_at
orders       id, user_id → users, status CHECK (COMPLETED | CANCELLED),
             total_amount, created_at, cancelled_at
order_items  id, order_id → orders, product_id → products,
             quantity CHECK (> 0), unit_price, UNIQUE (order_id, product_id)
```

- **Money is `BIGINT` whole rupiah**, never floating point, so there are no rounding errors.
- **`order_items.unit_price`** stores the price at purchase time, so later price changes don't alter past orders.
- **`cancelled_at` is set exactly when `status = 'CANCELLED'`**, enforced by a `CHECK` constraint.
- **Migrations** are embedded in the binary (`go:embed`) and recorded in `schema_migrations`. Each runs once, in its own transaction, under a PostgreSQL advisory lock, so two instances starting together don't run them twice.

## Tests

```bash
# Unit + handler tests (no database needed; integration tests skip themselves)
go test ./...

# Everything, including integration tests against a real PostgreSQL
psql -U postgres -c "CREATE DATABASE order_stock_test"   # once
TEST_DATABASE_URL="postgres://postgres:@localhost:5432/order_stock_test?sslmode=disable" go test ./...
```

On Windows PowerShell, set the variable with `$env:TEST_DATABASE_URL = "..."` first. With Docker Compose, the test database already exists: use `postgres://postgres:postgres@localhost:5433/order_stock_test?sslmode=disable`.

| Suite | What it covers |
|---|---|
| [`internal/service`](internal/service) | Validation rules; order creation and cancellation against an in-memory fake store (insufficient stock deducts nothing, prices come from the store, products locked in ID order) |
| [`internal/handler`](internal/handler) | HTTP status codes and the JSON error format, using Fiber's `app.Test` |
| [`internal/integration`](internal/integration) | The four stock rules with the example numbers above; overselling with 30 concurrent buyers; 20 concurrent cancels; mixed concurrent orders and cancels with no deadlocks |

The integration tests empty the tables before each test, so they refuse to run unless the database name contains `test`.

## Project structure

```
cmd/server/          entry point: config, database, migrations, graceful shutdown
internal/
  app/               builds the Fiber app and wires the layers (shared with tests)
  config/            settings from environment variables / .env
  database/          connection pool, migration runner, SQL migrations
  handler/           HTTP layer: parse requests, call services, write JSON
  service/           business rules: validation, stock logic, transactions
  repository/        all SQL
  model/             data structures shared by the layers
  apperror/          errors that are safe to return to clients
  integration/       end-to-end tests against PostgreSQL
docs/                Postman collection
```

Each layer has one job. Handlers know nothing about SQL, and repositories know nothing about HTTP. Services depend on small interfaces (`OrderStore`, `ProductStore`), which is what allows the fast unit tests with fake stores.

## Design decisions and trade-offs

- **Pessimistic row locking (`SELECT … FOR UPDATE`).** An order can contain several products and must be all-or-nothing, with a clear message naming the item that's short. Locking the rows, checking, then writing makes that straightforward. The cost is that orders for the *same* product wait for each other. Orders for different products don't. For extreme flash-sale traffic on one product, a queue or an in-memory counter (e.g. Redis) in front of the database would scale better.
- **`pgx` with plain SQL instead of an ORM.** The locking and the conditional updates are the most important part of the system, and plain SQL keeps them explicit and easy to review.
- **A second cancel returns `409`, not `200`.** Either way stock is never returned twice. An explicit `409 ORDER_ALREADY_CANCELLED` lets a client tell "you just cancelled it" apart from "it was already cancelled".
- **Fiber v2.** It was chosen when the project started on Go 1.24 (Fiber v3 requires Go 1.25+). v2 is now in maintenance mode; moving to v3 is a reasonable next step, and only the handler layer would change.
- **Not included:**
  - **Authentication.** Not required: users are seeded and selected in the client.
  - **Pagination** on the list endpoints. Fine for a test dataset; a real deployment would add `limit`/`cursor`.
  - **Deleting products.** Not required, and products referenced by orders must be kept for order history anyway.
  - **Frontend.** This repository contains the backend only.
