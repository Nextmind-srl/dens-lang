# Sign in with Google: results

Date: 2026-12-15.

## What was verified

The inline test starts a fake OpenID provider (a token endpoint and a key set with a freshly generated RSA key) and runs
the whole flow in-process:

| Case | Expected | Result |
|---|---|---|
| `/login` | 302 to the provider, `code_challenge_method=S256` | pass |
| good login, then `/me`, then `/logout`, then `/me` | session works, then 401 | pass |
| the code verifier sent to the token endpoint hashes to the challenge sent at login (PKCE) | equal | pass |
| callback with a state that was never issued | 400 | pass |
| wrong nonce, other app's audience, expired token, wrong issuer | 401 | pass |
| token signed by another key, unknown key id, `alg` other than RS256 | 401 | pass |
| email not verified | 401 | pass |

To check that the test is strict, each verification was removed from the generated Go by hand, one at a time (signature,
issuer, audience, expiry, nonce, verified email, algorithm, login state), and the test re-run: **all 8 removals made the test
fail**. One more check, the "unknown key id" error, can be removed without any test failing: that is an equivalent change, because the
empty key it then returns fails the signature check anyway and the token is still rejected with 401.

**Not verified:** the flow against the real Google (consent screen, real tokens, real key rotation). That needs an OAuth
client of your own; the steps are in the README. Until it is run, treat the Google part as untested.

## Size

Code only, tests excluded: 215 non-blank lines; the generated Go is about 920 non-blank lines of code (plus 165 `//line` source-map comments). No Go or Python version was written,
so no size comparison is claimed.

## What it changed in Dens

Three defects of the transpiler found while writing it, all fixed, each with a regression test (codegen tests are now 30):

| # | Problem | Fix |
|---|---|---|
| 1 | an explicit `I crypto/rand` was shadowed: the transpiler also imported `math/rand` for the name `rand`, and Go refused to build | an explicit import provides its package name |
| 2 | `TEST` blocks could use only a fixed list of packages and ignored the file's `I` lines | tests can use the packages the file imports, plus `url`, `base64`, `sha256`, `hex`, `slices` |
| 3 | the documented route option `[as text/html]` was not recognized (only `as text/html` without brackets), so the page came out as an escaped JSON string | the bracket form works; the old form too |

Dens has no RS256 or key-set support of its own: the verification
is written with Go's standard `crypto/rsa` inside the Dens source, which Dens allows because its bodies compile to Go.
