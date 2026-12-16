# MODULE: SQL (persistence)

```text
I database/sql
USE _ "modernc.org/sqlite"   // or any Go database/sql driver, e.g. "github.com/jackc/pgx/v5/stdlib" (Postgres), "github.com/go-sql-driver/mysql" (MySQL)
VAR db:*sql.DB
STORE Order in db [as "orders"] [dialect=sqlite|postgres|mysql]
```
Any Go `database/sql` driver works via `USE _ "<driver>"` (`dens build` runs `go mod tidy` automatically for external modules).
`STORE T` (T must have `id:i`) generates: `InitOrderTable() error` (create + add missing columns), `SaveOrder(v) (Order, error)` (insert when Id==0 and sets Id, else update),
`GetOrder(id) (Order, error)`, `ListOrder(where, args...) ([]Order, error)`, `PageOrder(where, limit, offset, args...) ([]Order, total, error)`,
`CountOrder(where, args...) (int, error)`, `DeleteOrder(id) error`, plus the transaction variants `SaveOrderTx`, `GetOrderTx`, `ListOrderTx`, `CountOrderTx`, `DeleteOrderTx` (first argument `tx`). `where` may end with `ORDER BY ...`.
**Column names are the field names exactly as declared in `T`** (`customerId:i` in `T` is the column `customerId`, never `customer_id`; the table name defaults to the lower-case type name, or `as "orders"`). Use these names in every free `where` and `QUERY` (`ListOrder("customerId = ?", id)`).
Slice and map fields are stored as JSON text; bool as 0/1.

Joins and aggregates in one query (avoid one query per row):
```text
QUERY name(p1:t1,p2:t2)->[]Row in db [dialect=sqlite|postgres|mysql] "SELECT ... WHERE (:p1 = '' OR col = :p1) LIMIT :p2"
```
`:p` binds a parameter (repeat freely) as `?` (SQLite/MySQL default) or `$1, $2, ...` (`dialect=postgres`, also inherited automatically from a `STORE ... in db dialect=postgres` on the same `db`); the selected columns fill `Row`'s fields in order. `->[]Row` all rows, `->Row` first row (error if none), `->i`/`->s` one value.
Optional filters like `(:x = '' OR col = :x)` disable indexes: for a lookup by key write a dedicated QUERY with `WHERE col = :key`.

Transactions: `TX in db { ... }` gives `tx *sql.Tx`; any `!`/`FAIL` inside rolls back, otherwise it commits.
**Inside `TX in db { }` use only `tx` and the `*Tx` functions** (`GetOrderTx(tx, id)`, `ListOrderTx(tx, where, args...)`, `CountOrderTx(tx, where, args...)`, `SaveOrderTx(tx, v)`, `DeleteOrderTx(tx, id)`, `tx.Exec`, `tx.Query`). A read through the global `db` (`GetOrder(id)`) waits for a connection that the transaction already holds: with `SetMaxOpenConns(1)` (recommended for SQLite) it blocks forever and the service stops answering.
```text
F transfer(from:i,to:i,cents:i64)->?{
TX in db {
_ = tx.Exec("UPDATE accounts SET cents = cents - ? WHERE id = ?", cents, from)!
_ = tx.Exec("UPDATE accounts SET cents = cents + ? WHERE id = ?", cents, to)!
}
R nil
}
```
Open: `d := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")!` then `d.SetMaxOpenConns(1)`, `db = d`, `InitOrderTable()!`.

**Postgres (tested on a real server).** With `dialect=postgres` every generated statement uses `$1, $2, ...`, and `i`/`i64` columns map to `BIGINT` (matching 64-bit Go `int` and SQLite `INTEGER`). The free `WHERE` clause you pass to `List<T>(...)`/`Count<T>(...)`/`Page<T>(...)` is still written with `?` (`ListTodo("id=?", id)`): the generated code rewrites it to `$n` at run time and leaves `?` inside string literals alone. Verified with `lib/pq` on PostgreSQL 14 & 16 (Todo-Backend `bench/run_postgres.sh`, Order Fulfillment + Schemathesis, ERP Backend).

**MySQL / MariaDB.** `STORE ... dialect=mysql` (alias `mariadb`) creates `id BIGINT AUTO_INCREMENT`, `BIGINT`, `DOUBLE` and `LONGTEXT NOT NULL DEFAULT ('')` columns (needs MySQL >= 8.0.13 or MariaDB >= 10.2.1), reads the new id with `LastInsertId`, and quotes reserved column names with backticks. In a hand-written WHERE clause use backticks too: ``ListRec("n32 = ? ORDER BY `order`", 2)``. MySQL cannot store `NaN`/`Infinity` in a `DOUBLE`.

**Reading native columns and NULL.** A `QUERY` result column is read through a NULL-tolerant scanner: a `NULL` is the zero value (`0`, `""`, `false`) and a native `BOOLEAN` fills a `b` field. Any other column type (`uuid`, `jsonb`, `timestamptz`, `inet`, arrays, `json`, `decimal`, `enum`, ...) can be read into an `s` field as text; see `examples/db_matrix/RESULTS.md` for the formats. Raw `db.Exec`/`tx.Exec` use the driver's own placeholders (`$1` on Postgres, `?` elsewhere).
