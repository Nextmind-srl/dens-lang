# Results

Run against: PostgreSQL 16.2 (private instance, no libxml), MySQL 9.7.4, Redis 8 (private instances over unix sockets).
Gemini ran the Postgres suite and the Todo-Backend/ERP/Order Fulfillment examples on PostgreSQL 14.

| Project | Test blocks | Result |
|---|---|---|
| `postgres/` | 10 (ints, floats, bools, strings, NUL char, JSON columns, CRUD/paging, TX, native read, native write) | PASS |
| `mysql/` | 10 (same list) | PASS |
| `redis/` | 1 (the whole API, including 100 concurrent requests) | PASS |

## What each type does

| Dens type | Postgres column | MySQL column | Notes |
|---|---|---|---|
| `i`, `i64`, `money` | `BIGINT` | `BIGINT` | full 64-bit range round-trips (`-9223372036854775808 .. 9223372036854775807`) |
| `f` | `DOUBLE PRECISION` | `DOUBLE` | Postgres keeps `NaN` and `Infinity`; MySQL refuses both (error 1264) |
| `b` | `INTEGER` 0/1 | `INTEGER` 0/1 | a native `BOOLEAN`/`TINYINT(1)` is also read correctly by `QUERY` |
| `s`, `d`, `ts`, enum, FSM | `TEXT` | `LONGTEXT` | 1 MiB, emoji, CJK, quotes, `'; DROP TABLE`, `?`, `$1`, `:name` round-trip; Postgres rejects the NUL character (`\x00`) with an error, MySQL stores it |
| `[]T`, `{k:v}` | `TEXT` (JSON) | `LONGTEXT` (JSON) | nil/empty slices and maps come back empty |

Reading native columns through `QUERY` (every column filled a Dens `s`, `i`, `i64`, `f` or `b` field):

* Postgres, 35 types: `smallint integer bigint numeric real double money char varchar text bytea boolean date time timetz timestamp timestamptz interval uuid json jsonb inet cidr macaddr bit varbit int4range daterange tsvector point integer[] text[] enum composite`. Not tried here: `xml` (the test server was built without libxml).
* MySQL, 31 types: `tinyint smallint mediumint int bigint decimal float double bit bool char varchar tinytext text mediumtext longtext binary varbinary tinyblob blob date time datetime timestamp year enum set json point(ST_AsText) int unsigned bigint unsigned`.
* A `NULL` reads as the zero value (`0`, `""`, `false`).
* Formats to know: Postgres `date`/`time`/`timestamp` arrive as RFC 3339 text with a placeholder date for `time` (`0000-01-01T13:45:10Z`); cast in SQL (`col::text`, `to_char`) when you want another shape. MySQL dates arrive as `2024-02-29`, `13:45:10`, `2024-02-29 13:45:10.123`. `numeric`/`decimal` read into an `f` field lose digits beyond about 15 significant ones: read them as `s` to keep every digit. `bytea`/`BINARY` arrive as raw bytes in a Go string.

## Bugs this found in the transpiler (all fixed, with tests)

1. **Postgres: `?` in `List/Count/Page` WHERE clauses** was not rewritten to `$1`. Fixed by a run-time rewrite (leaves `?` inside string literals alone).
2. **Postgres: `int` columns were `INTEGER`** (32 bit) while Go `int` is 64 bit: `total_cents = 99900000000` overflowed (found by Gemini on PostgreSQL 14). Now `BIGINT`.
3. **`QUERY` read `bool` as an integer**: a native `boolean` (Postgres) failed with a scan error. Now every result column goes through a NULL-tolerant scanner.
4. **`NULL` in any `QUERY` column** (LEFT JOIN, `MAX()` over no rows) failed with "converting NULL to int is unsupported". Now it reads as the zero value.
5. **MySQL had no dialect**: `AUTOINCREMENT`, `RETURNING id`, `TEXT DEFAULT ''` and `"quoted"` identifiers do not exist there. `dialect=mysql` (alias `mariadb`) now emits `AUTO_INCREMENT`, `LastInsertId`, `LONGTEXT DEFAULT ('')` and backtick quoting.

## What is not done

* Raw SQL you write yourself (`db.Exec`, `tx.Exec`) keeps the placeholder style of the driver: `$1` on Postgres, `?` on MySQL/SQLite. Only `STORE`/`QUERY` and the `List/Count/Page` WHERE clause are translated for you.
* MySQL 5.7 is not supported (`DEFAULT ('')` needs 8.0.13+). MariaDB was not run: only the MySQL-compatible syntax was checked against MySQL 9.7.
* No `STORE` for NoSQL: Redis works through the Go client (`USE "github.com/redis/go-redis/v9"`) with plain Go statements in `F` bodies. A declarative `STORE` for Redis hashes or MongoDB documents is a language feature that does not exist yet.
* Connection pooling is the driver's default: the generated code never calls `SetMaxOpenConns` (set it in your `openDB`).
