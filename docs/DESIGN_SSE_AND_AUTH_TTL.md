# Design: native SSE routes + expiring AUTH tokens

**Status:** implemented, tested (`internal/codegen/codegen_macros_test.go`:
`TestSSERouteStreamsEventsAndIsNilSafeElsewhere`, `TestAuthSignTTLExpiresVerifyChecksExp`),
documented in `DENS_SPEC_V1.md` §6/§7 and `DENS_AI_MANUAL.md`. Both are additive: no existing
`.dens` program's behavior changes.

## Why

Found while writing the Wave 1 spec to port a real Quarkus/Java backend
(`AI-Data-Dashboard-source`) to Dens:

1. Its chat endpoint needs `text/event-stream` (incremental tokens as they're generated). Dens's
   `HTTP` macro only ever wrote one response once (`res` computed, one `w.Write`/`io.Copy`/JSON
   encode) — no construct let a handler push bytes progressively with explicit flushes in between.
2. Its JWTs expire after 1 hour. Dens's `AUTH.sign`/`verify` signs a token with exactly three fixed
   claims (`u`,`r`,`t`) and **no expiry check at all** — a token signed with the existing `AUTH` never
   expires. Using it as-is for a real auth system would have been a silent security regression.

Both gaps are generic — any Dens program with a chat/live-feed endpoint or with real login sessions
hits them — so they were implemented in the transpiler itself rather than worked around once in
`backend-dens/`.

## SSE: the `[sse]` route modifier

Design choice: **add a field to `ReqCtx`, not a new handler signature.** An earlier option was a
handler shape like `F h(ctx:ReqCtx, sse:SSE)`, but that would have meant two different handler
calling conventions in the codegen depending on a route modifier — more surface area, and every
existing pattern (`()`,`(ctx)`,`(body:T)`,`(ctx,body:T)`) would need an SSE variant. Instead:

- `ReqCtx.SSE *SSE` — `nil` on every route without `[sse]`. Every `*SSE` method is nil-receiver-safe
  (checks `s == nil` first) and returns a plain error instead of panicking, so a handler reused on a
  non-`[sse]` route by mistake fails loud-but-safe rather than crashing the server.
- `SSE.Send(event, data any) error` — JSON-encodes `data`, writes `event: ...\ndata: ...\n\n` (one
  `data:` line per line of the encoded JSON, per the SSE spec), flushes immediately.
- `SSE.Comment(text) error` — writes `: text\n\n` (keep-alive ping, invisible to `EventSource`).
- `SSE.Started() bool` — true after the first successful `Send`/`Comment`. The codegen uses this: if
  the handler returns an error *before* anything was flushed, the normal error path still runs (real
  status code, JSON body) — the stream only "commits" to an implicit 200 on the first actual write,
  matching how `net/http` itself defers sending status 200 until the first `Write`.
- `SSE.Done() <-chan struct{}` — closes on client disconnect (`r.Context().Done()`), for a handler
  loop to check between sends.

Codegen: a `[sse]` route forces `needCtx`, and right before calling the handler checks
`w.(http.Flusher)` (returning 500 JSON `"streaming unsupported"` if the `ResponseWriter` can't flush —
true for every real HTTP server, only relevant to a custom test `ResponseWriter`) and builds `ctx.SSE`.
`Content-Type: text/event-stream; charset=utf-8`, `Cache-Control: no-cache`, `Connection: keep-alive`,
and `X-Accel-Buffering: no` are written lazily by `SSE.Send`/`SSE.Comment` on the first flush, so
auth rejections and pre-flush handler errors still fall through to the normal JSON error response
with `application/json`. Once `ctx.SSE.Started()` is true, the dispatcher returns immediately after
the handler finishes.

Not combined with `[stream]` (request-body streaming) or `[as mime]` (raw response body) on the same
route — `[sse]` owns the response body itself.

## AUTH: `signTTL` + an `exp` check in `verify`

`AUTH.sign(userId, role, tenantId, secret)` is unchanged (now a thin wrapper calling
`signTTL(..., ttlSeconds: 0, ...)`) — still never expires, so no existing token/program changes
behavior. New: `AUTH.signTTL(userId, role, tenantId string, ttlSeconds int, secret string) string`
adds an `"exp"` claim (`time.Now().Add(ttlSeconds * time.Second).Unix()`, as a string, inside the same
JSON payload as `u`/`r`/`t`) when `ttlSeconds > 0`. `verify` now checks: if the decoded claims contain
`"exp"`, parse it and reject with `HTTPErr(401, "token expired")` once `time.Now().Unix() >= exp`; a
token with no `exp` claim (anything signed by plain `sign`, or `signTTL` with `ttlSeconds<=0`) skips
the check entirely, exactly as before.

Deliberately **not** added: arbitrary extra claims (`jti`, `groups[]`). The immediate need (porting a
real RBAC system with multiple effective roles per user, see `DENS_PORTING_WAVE1_SPEC.md` §0.3) is
better served by recomputing effective roles from the database on every permission check (more
correct than baking them into a token that can go stale until the next refresh) and by blacklisting
revoked tokens by their own hash rather than a separate `jti`. Adding a generic claims map to `AUTH`
would touch `ReqCtx`'s fixed `UserId`/`Role`/`TenantId` fields and every caller of `verify` — a bigger,
riskier change than this port currently needs. Worth reopening if a second real use case asks for it.

## Tests

`internal/codegen/codegen_macros_test.go`:
- `TestSSERouteStreamsEventsAndIsNilSafeElsewhere` — transpiles a 2-route program, runs it through
  `httptest`, asserts the exact SSE wire format (including the no-event-name case), the content type,
  `rec.Flushed`, and that calling `ctx.SSE.Send` on a plain route returns the nil-safe error string
  instead of panicking.
- `TestAuthSignTTLExpiresVerifyChecksExp` — signs with `ttlSeconds=1`, sleeps 1.2s (real `time.Sleep`
  inside the generated `TEST`), asserts `verify` now rejects it, and asserts plain `sign` still never
  expires.

Also manually verified end-to-end on a standalone example (not committed): built with the modified
compiler, ran the real binary, `curl`'d `/events` and confirmed chunked transfer + correct SSE frames
and headers on the wire, not just in the unit test.
