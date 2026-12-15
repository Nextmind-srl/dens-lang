# "Sign in with Google" in Dens

A small web app that signs users in with Google (OpenID Connect, authorization code flow with PKCE), written in **Dens**,
a macro language that transpiles to Go: 4 files / 215 non-blank lines, plus a test file that runs a fake OpenID provider.

What it does: `/login` redirects to Google, `/auth/callback` exchanges the code, verifies the ID token (RS256 signature
against Google's published keys, issuer, audience, expiry, nonce, verified email) and opens a session cookie,
`/me` returns the signed-in user, `/logout` ends the session.

**Status:** the inline test (fake provider, 8 kinds of bad token or state, PKCE check) passes. The flow against the real
Google has to be tried with your own OAuth client, see below: **it has not been run against Google by the author.**
See [RESULTS.md](RESULTS.md).

## Try it with your Google account

1. In the [Google Cloud console](https://console.cloud.google.com/) pick or create a project, configure the OAuth consent
   screen (while it is in "Testing" mode, add your account as a test user), then **APIs & Services > Credentials >
   Create credentials > OAuth client ID > Web application**.
2. Add `http://localhost:8080/auth/callback` as an *authorized redirect URI*. Copy the client ID and the client secret.
3. Build and run. The secret goes only in the environment, never in a file:

```powershell
# Windows PowerShell
$env:GOOGLE_CLIENT_ID = "<your client id>"
$env:GOOGLE_CLIENT_SECRET = "<your client secret>"
dens build .
.dens_build\google_login\google_login.exe
```

```bash
# Linux / macOS
export GOOGLE_CLIENT_ID=... GOOGLE_CLIENT_SECRET=...
dens build . && .dens_build/google_login/google_login
```

4. Open <http://localhost:8080>, click *Sign in with Google*, then open `/me`.

| Variable | Meaning | Default |
|---|---|---|
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | your OAuth client | required |
| `PORT` | listen port | `8080` |
| `BASE_URL` | public URL, used for the redirect URI (must match the console) | `http://localhost:$PORT` |
| `OIDC_AUTH_URL`, `OIDC_TOKEN_URL`, `OIDC_JWKS_URL`, `OIDC_ISSUERS` | other OpenID providers or a test double | Google's |

Behind HTTPS (`BASE_URL` starting with `https://`) the session cookie also gets the `Secure` flag.

## Files

| File | Content |
|---|---|
| `01_config.dens` | configuration from the environment, state, random tokens |
| `02_oidc.dens` | provider key set (cached, refetched on an unknown key id), RS256 verification, claim checks |
| `03_routes.dens` | the five routes, PKCE, state and nonce, session cookie |
| `04_server.dens` | `main` |
| `05_test.dens` | inline test with a fake OpenID provider (token endpoint and key set) |

## Limits

Sessions and pending logins live in memory (one instance, lost on restart); no refresh tokens, no sign-out at Google,
no clock-skew allowance. It is an example, not a hardened auth library.
