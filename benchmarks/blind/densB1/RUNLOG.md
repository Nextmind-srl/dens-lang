Build errors before first suite run:
- views.dens line 12: unrecognized directive for ->map[string]any return type; changed to ->{s:any}
- gofmt illegal character '?' : '??' in package-level VAR initializer unsupported; moved to init()
- go build: '| first' returns a slice not an element (6 type errors); replaced with filter + len check + xs[0]

Attempt 1: 157/157 passed. No fixes needed after build.
