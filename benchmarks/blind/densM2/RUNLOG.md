# Run log
Build errors before the first suite run:
- gofmt error on `AUTH.setSecret(os.Getenv("JWT_SECRET") ?? "dev-secret")` (`??` not allowed inside a call argument): moved to its own line `secret := os.Getenv(...) ?? "dev-secret"`.

Runs:
1. attempt 1: ~30/157 - every authed route returned 403 (empty role rejected by auth=*); changed AUTH.sign role to "user".
2. attempt 2: 69/157 - server process was killed externally mid-run (shared machine); no code change, restarted from a private binary copy.
3. attempt 3: 82/157 - server killed again mid-run (after feed); no code change.
4. attempt 4: 157/157 - all 13 folders passed.
