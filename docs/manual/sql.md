# MODULE: SQL (persistence)

```text
I database/sql
USE _ "modernc.org/sqlite"   // or any Go database/sql driver, e.g. "github.com/jackc/pgx/v5/stdlib" (Postgres), "github.com/go-sql-driver/mysql" (MySQL)
VAR db:*sql.DB
STORE Order in db [as "orders"] [dialect=sqlite|postgres]
```
Any Go `database/sql` driver works via `USE _ "<driver>"` (`dens build` runs `go mod tidy` automatically for external modules).
`STORE T` (T must have `id:i`) generates: `InitOrderTable() error` (create + add missing columns), `SaveOrder(v) (Order, error)` (insert when Id==0 and sets Id, else update),
`GetOrder(id) (Order, error)`, `ListOrder(where, args...) ([]Order, error)`, `PageOrder(where, limit, offset, args...) ([]Order, total, error)`,
`CountOrder(where, args...) (int, error)`, `DeleteOrder(id) error`, plus `SaveOrderTx`/`DeleteOrderTx(tx, ...)`. `where` may end with `ORDER BY ...`.
Slice and map fields are stored as JSON text; bool as 0/1.

Joins and aggregates in one query (avoid one query per row):
```text
QUERY name(p1:t1,p2:t2)->[]Row in db [dialect=sqlite|postgres] "SELECT ... WHERE (:p1 = '' OR col = :p1) LIMIT :p2"
```
`:p` binds a parameter (repeat freely) as `?` (SQLite/MySQL default) or `$1, $2, ...` (`dialect=postgres`, also inherited automatically from a `STORE ... in db dialect=postgres` on the same `db`); the selected columns fill `Row`'s fields in order. `->[]Row` all rows, `->Row` first row (error if none), `->i`/`->s` one value.
Optional filters like `(:x = '' OR col = :x)` disable indexes: for a lookup by key write a dedicated QUERY with `WHERE col = :key`.

Transactions: `TX in db { ... }` gives `tx *sql.Tx`; any `!`/`FAIL` inside rolls back, otherwise it commits.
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
