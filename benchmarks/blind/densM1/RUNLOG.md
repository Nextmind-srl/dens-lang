# RUNLOG
Build errors before first suite run:
- main.dens line 223: unrecognized Dens directive `F (u:*User) idOrNone()->i{` (no methods) -> changed to plain function `idOrNone(u:*User)`
- gofmt error: pipeline inside a map literal value (main.dens:97) -> computed favCount in a separate line first
- no binary produced: 'function main is undeclared' (forgot F main) -> added F main() with mux/RegisterRoutes/ListenAndServe
- (runtime, not build) auth=* returned 403 because token role was empty -> sign with role user

Suite runs:
1 | 0/157 | server binary absent (no F main yet); suite run against nothing
2 | n/a | run killed with the shell before output (server not detached)
3 | partial (only 401 handling fixed; all authed calls 403) | 401 body mapped to token: is missing; token role was empty
4 | 157/157 | signed tokens with role user; all folders pass
