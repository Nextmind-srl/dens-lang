# RUNLOG
Build errors before first suite run:
1. listArticles: "invalid guard branch: ?(.userId == favUser[0].Id)" (pipeline inside guard value) -> computed favUid with a guard, then a plain pipeline
2. go build: AUTH ids are strings (mismatched int/string in helpers.dens) -> strconv.Itoa on AUTH.sign, strconv.Atoi on rc.UserId

Suite runs:
Attempt 1: 142/157 approx (comments, feed, pagination, errors-articles had failures) - `xs = xs | ?(...)` transpiles to clearing xs before iterating, so deletes wiped everything
Attempt 2: 157/157 - fixed by using a temp variable (`kept := xs | ?(...)`; `xs = kept`)
