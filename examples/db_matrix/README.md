# Databases and Go libraries in Dens

Dens is a macro language over Go, so any Go library is a `USE` or an `I` away: database drivers, a Redis client, a
cloud SDK. This example shows it with three real servers and says plainly what Dens does for you and what stays plain Go.
It is also a test matrix: the tests are the proof, there is no server code to read.

| Folder | Server tested | What it checks |
|---|---|---|
| `postgres/` | PostgreSQL 16 | `STORE dialect=postgres` with every Dens type, edge values, `NULL`, `TX`, rollback, 35 native column types read through `QUERY`, writes into `uuid`/`timestamptz`/`jsonb`/`inet`/arrays |
| `mysql/` | MySQL 9.7 | `STORE dialect=mysql` (alias `mariadb`) with every Dens type, edge values, `NULL`, `TX`, 31 native column types read through `QUERY`, writes into `datetime(6)`/`json`/`decimal`/`bigint unsigned` |
| `redis/` | Redis 8 | A NoSQL-backed HTTP API using the Go client `go-redis` straight from Dens: strings with TTL, counters (100 concurrent `INCR`), sorted set, list queue, hash, set |

## 1. Add a Go library in three lines

```text
I database/sql                              // Go standard library: plain import
USE _ "github.com/lib/pq"                   // external module, blank import: a database/sql driver registers itself
USE "github.com/redis/go-redis/v9"          // external module you call by name (redis.NewClient, redis.Nil, ...)
```

* `I <package>` is for the **Go standard library** (`I database/sql`, `I net/http/httptest`).
* `USE "<module>"` is for any **external Go module**; `USE _ "<module>"` is the blank-import form for **drivers**
  (code that registers itself, you never name it). `USE "<module>" as alias` renames it.
* There is no manifest to write. `dens build` / `dens test` run `go mod tidy`, which downloads the module and
  its dependencies (the machine needs the Go module proxy or a `GOPROXY` mirror).
* Then use it with plain Go statements inside any `F` body. Nothing else in Dens changes.

| Database | `USE` line | `sql.Open` driver name | DSN example |
|---|---|---|---|
| SQLite | `USE _ "modernc.org/sqlite"` (pure Go, no CGo) | `"sqlite"` | `todos.db?_pragma=busy_timeout(5000)` |
| PostgreSQL | `USE _ "github.com/lib/pq"` (or `github.com/jackc/pgx/v5/stdlib`, driver name `"pgx"`) | `"postgres"` | `host=localhost port=5432 user=postgres password=... dbname=app sslmode=disable` |
| MySQL / MariaDB | `USE _ "github.com/go-sql-driver/mysql"` | `"mysql"` | `user:password@tcp(localhost:3306)/app` |
| Redis | `USE "github.com/redis/go-redis/v9"` | (not SQL) | `redis.NewClient(&redis.Options{Addr: "localhost:6379"})` |

## 2. SQL databases: `STORE`, `QUERY`, `TX`

```text
M main
I database/sql
USE _ "github.com/lib/pq"

T Todo(id:i,title:s,done:b,order:i)
STORE Todo in db as "todos" dialect=postgres      // dialect=sqlite (default) | postgres | mysql (alias mariadb)
VAR db:*sql.DB

F openDB(dsn:s)->?{
d := sql.Open("postgres", dsn)!
d.SetMaxOpenConns(8)
db = d
InitTodoTable()!                                   // CREATE TABLE IF NOT EXISTS + add missing columns
R nil
}
```

What the `dialect` changes in the generated Go:

| | sqlite (default) | postgres | mysql / mariadb |
|---|---|---|---|
| placeholders | `?` | `$1, $2, ...` | `?` |
| key | `INTEGER PRIMARY KEY AUTOINCREMENT` | `SERIAL PRIMARY KEY` | `BIGINT AUTO_INCREMENT PRIMARY KEY` |
| `i`, `i64`, `money` | `INTEGER` | `BIGINT` | `BIGINT` |
| `f` | `REAL` | `DOUBLE PRECISION` | `DOUBLE` |
| `s`, dates, enum, JSON | `TEXT` | `TEXT` | `LONGTEXT NOT NULL DEFAULT ('')` (MySQL >= 8.0.13, MariaDB >= 10.2.1) |
| new id | `RETURNING`/`LastInsertId` | `RETURNING id` | `LastInsertId` |
| reserved column names (`order`, `group`, ...) | `"order"` | `"order"` | `` `order` `` |

What stays yours:

* `ListTodo("done = ? ORDER BY id", 0)` always takes `?` (a `b` field is stored as 0/1, so compare with 0/1); on Postgres the generated code rewrites it to `$1`. Raw `db.Exec`/`tx.Exec` use the driver's own style (`$1` on Postgres, `?` on MySQL/SQLite).
* `QUERY name(a:i)->[]Row in db "SELECT ... WHERE x = :a"` binds `:a` for the dialect of the `STORE` on the same `db`.
* A `NULL` in a `QUERY` result is the zero value (`0`, `""`, `false`); a native `BOOLEAN` fills a `b` field.
* Anything else the database offers (`uuid`, `jsonb`, `timestamptz`, `inet`, arrays, `json`, `decimal`, `enum`, ...) is read into an `s` field as text and written from a string parameter. The exact formats are in [RESULTS.md](RESULTS.md).
* Connection pooling is the driver's default (`SetMaxOpenConns` is yours to call).

## 3. NoSQL: Redis through its Go client

Dens has no `STORE` for NoSQL, so the client is used directly: that is the point of the example. `redis/01_api.dens`
is 185 lines, 12 routes, and every handler is ordinary Go calls plus Dens routing:

```text
VAR rdb:*redis.Client
VAR bg:context.Context=context.Background()

HTTP POST /counter/:name incr
F incr(ctx:ReqCtx)->?any{
n, err := rdb.Incr(bg, "counter:"+ctx.Params["name"]).Result()
FAIL err != nil 500 "redis error"
R J.obj("name", ctx.Params["name"], "value", n)
}
```

`FAIL err == redis.Nil 404 "..."` turns a missing key into a clean 404; `J.obj`, `J.str`, `J.strs`... work as in any route.
The same recipe fits MongoDB, DynamoDB or an S3 SDK: `USE "<module>"`, call it from an `F`.

## 4. Run them

```bash
# Postgres: an empty database; only the tables recs, nat, nw and the types mood, pair are dropped and recreated
PG_DSN="host=localhost port=5432 user=postgres password=postgres dbname=dens_test sslmode=disable" dens test examples/db_matrix/postgres

# MySQL >= 8.0.13 or MariaDB >= 10.2.1: the database must exist
MYSQL_DSN="root:secret@tcp(localhost:3306)/dens_test" dens test examples/db_matrix/mysql

# Redis (flushes ALL keys of the server it connects to: use a throw-away instance)
REDIS_NET=tcp REDIS_ADDR=localhost:6379 dens test examples/db_matrix/redis
```

`dens build examples/db_matrix/redis` also produces the server binary (`REDIS_ADDR`, `PORT` from the environment).
Todo-Backend, the ERP backend and Order Fulfillment (with Schemathesis, 1,390/1,390 checks) also ran on PostgreSQL 14: see their `RESULTS.md`.

Results and the bugs this found in the transpiler: [RESULTS.md](RESULTS.md).
