# RUNLOG

## Build errors before the first suite run
- handlers.dens:11 gofmt error: `FAIL Creds{Email: email}.Validate() != nil ...` (composite literal + method call inside FAIL not parsed) -> moved it into a validEmail helper that uses a local variable.
- helpers.dens:16,40 type errors: AUTH.sign takes a string uid and ReqCtx.UserId is a string -> strconv.Itoa on sign, strconv.Atoi (?? 0) on verify.
- Build succeeded but produced no binary (module had no `F main()`) -> added F main() with http.NewServeMux, RegisterRoutes, ListenAndServe on PORT.

## Suite runs
1. 0/157 - run against nothing: the binary did not exist yet and the server was not running (I had not noticed the missing F main binary).
2. 149/157 - favorites 3/9, feed 10/12: tagList serialised as null for articles created without tags.
3. 149/157 - tried slices.Concat([]string{}, ...) for tagList, still nil (Concat of empty inputs returns nil).
4. 157/157 - tagList helper using append([]string{}, J.strs(...)...) gives an empty non-nil slice.
