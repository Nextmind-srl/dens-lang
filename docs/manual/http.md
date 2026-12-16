# MODULE: HTTP (web APIs)

```text
HTTP GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD /api/items/:id handlerFn [auth=*|Admin,Editor] [status=201] [lock] [stream] [audit=ACTION] [as text/csv]
HTTP * [lock]          // options applied to every route of the module (use /:key... for multi-segment wildcard paths)
```
Generates `RegisterRoutes(mux *http.ServeMux)`. A server: `M main` + `F main(){ mux := http.NewServeMux()` / `RegisterRoutes(mux)` / `log.Fatal(http.ListenAndServe(":"+port, mux)) }`.
- Handler: `F h(ctx:ReqCtx)->?any` (also `()`, `(body:T)`, `(ctx:ReqCtx, body:T)`; return `R` or `?R`). The result is written as JSON.
- `ReqCtx`: `UserId`, `Role`, `TenantId`, `Method`, `Path` (raw escaped path), `RawQuery`, `Body` are strings; `BodyReader` is `io.Reader` (with `[stream]`, `ctx.Body` is not buffered in RAM and `ctx.BodyReader` is the unread `r.Body`); `Params`, `Query`, `Headers` are `map[string]string` (`ctx.Params["id"]`, `ctx.Query["limit"]`). `ctx.Headers["Host"]` is the request host (`localhost:8080`), for building absolute URLs. `ctx.QueryAll` is `map[string][]string` with every value of a repeated parameter (`?tags=a&tags=b`). `ctx.Out` is a `map[string]string` of response headers: `ctx.Out["Allow"] = "GET, HEAD"` is sent with the success AND the error response (`FAIL ... 405 "..."`); lowercase `x-*` keys preserve exact casing; `ctx.Out[":status"] = "206"` overrides the success status code. With `[as application/xml]` (or any raw content type), returning `io.ReadCloser`/`io.Reader` streams directly via `io.Copy` (and closes `ReadCloser`), `[]byte` writes raw bytes, `nil` writes no body, and a `string` from `HTTPErrorBody` is written raw instead of JSON-encoded.
- `[auth=*]`: needs `Authorization: Bearer <t>` or `Token <t>` (any valid token, any role), else 401; `[auth=Admin,Editor]` checks the role (403). Without `[auth]` a valid token still fills `ctx.UserId` (optional auth).
  `AUTH.sign(uid, role, tenant, "")` makes a token (`uid` is a STRING); `AUTH.setSecret(s)`; optional hook `AuthCheck = fn` (`fn(ctx:ReqCtx)->?`).
- `[status=201]` success code; `[status=204]` sends no body. `[lock]` = one RW lock for all routes (GET read, others write): use it with module `VAR` state.
- Errors: `FAIL cond 404 "article: not found"` (also 401/403/409/422; computed text: `FAIL cond 422 => k + ": can't be blank"`).
  Default body `{"error": msg}`; change it with `HTTPErrorBody = fn` (`fn(status:i,msg:s)->any`) inside `F init(){ }`. For access to the request, use `HTTPErrorBodyCtx = fn` (`fn(ctx:ReqCtx,status:i,msg:s)->any`) instead: it runs before the headers are written, so it can set `ctx.Out[...]` (e.g. a request id also echoed in the body). Routes with a `ReqCtx` use it when set.
- JSON input/output with `J`: `in := J.sub(ctx.Body, "user")`, `J.str(in, "name")`, `J.str(in, "bio", u.Bio)` (default when the key is ABSENT),
  `J.strs(in, "tags")` (never nil), `J.int`, `J.float`, `J.bool` (same optional default: `J.int(in, "order", t.Order)` keeps `t.Order` when the key is absent), `J.present(in, "k")` (key exists, even null), `J.has` (non-null), `J.path(raw, "a.0.b")`,
  `J.obj("k", v, ...)` builds a map, `J.encode(v)`.

```text
M notesapi
T Note(id:i,title:s,tags:[]s)
VAR notes:[]Note
HTTP * [lock]
HTTP POST /api/notes addNote [auth=*] [status=201]
HTTP GET /api/notes listNotes
HTTP DELETE /api/notes/:id delNote [auth=*] [status=204]
F init(){
HTTPErrorBody = errBody
}
F errBody(status:i,msg:s)->any{
R J.obj("errors", []string{msg})
}
F addNote(ctx:ReqCtx)->?any{
in := J.sub(ctx.Body, "note")
title := J.str(in, "title")
FAIL title == "" 422 "title: can't be blank"
n := Note{Id: len(notes) + 1, Title: title, Tags: J.strs(in, "tags")}
notes += n
R J.obj("note", n)
}
F listNotes(ctx:ReqCtx)->any{
tag := ctx.Query["tag"]
xs := notes | ?(tag == "" || slices.Contains(.tags, tag))
R J.obj("notes", xs, "count", len(xs))
}
F delNote(ctx:ReqCtx)->?any{
before := len(notes)
notes = notes | ?(strconv.Itoa(.id) != ctx.Params["id"])
FAIL len(notes) == before 404 "note: not found"
R nil
}
```

- Do not combine `HTTP * [lock]` with `[stream]` routes that run concurrently: the lock serializes every request, and clients that overlap two requests (a body generator that issues another request) deadlock. Prefer a `sync.Mutex` around the critical section.
