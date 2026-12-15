# Build errors before first suite run
1. gofmt error app.dens:145 (pipeline inside map literal): computed favoritesCount into a variable first and used a guard assignment for the optional body field.
attempt 1: 0/157 - server was not running (launch problem, not a code result)
attempt 2: 0/157 - server process died between calls (background launch issue), no code change
attempt 3: 157/157 - server relaunched as background task; all folders passed
