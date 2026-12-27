# Production configuration and hardening (Phase 17A)

Operator deploy steps remain in [DEPLOY.md](DEPLOY.md). Phase 17A only validates and documents local behaviour. Production deployment authorisation in [DECISIONS.md](DECISIONS.md) is still required before any live environment.

## Environment separation

| Variable | development | test | production |
| --- | --- | --- | --- |
| `APP_ENV` | `development` | `test` | `production` |
| `DATABASE_URL` | local Postgres | isolated `*_test` database | managed Postgres, not localhost |
| `WEB_ORIGIN` | Vite or gate origin | gate origin | HTTPS app origin (Cloudflare Pages) |
| `PUBLIC_API_ORIGIN` | optional | optional | required HTTPS API origin (Railway) |
| `FILE_ROOT` | defaults to `../var/files` when unset | from env or default | required absolute persistent path |
| `EMAIL_PROVIDER` | `mailpit` only | `memory` or `mailpit` | `ses` only |
| `PAYMENT_PROVIDER` | `simulator` default | fixture or simulator | `razorpay` only |

`VARYAA_DEMO_ADAPTER=1` is accepted only when `APP_ENV=test`. Catalogues seed, admin bootstrap, simulator payments, and `local_fixture` pricing are refused in production.

## Startup validation

`go run ./cmd/varyaa` loads configuration through `api/internal/config`, then `ValidateRuntime()` before serving:

- rejects placeholder authentication secrets and fictional payment credentials in production;
- requires `PORT`, `FILE_ROOT`, and `PUBLIC_API_ORIGIN` in production;
- checks that `FILE_ROOT` is absolute, writable, and not the disposable `var/files` tree;
- verifies Razorpay, SES, and payment provider combinations without sending network mail or charges.

Migrations must be applied with `go run ./cmd/varyaa migrate` before traffic. The server calls `db.VerifyCompatible` on startup.

## HTTP hardening

- **Sessions:** `HttpOnly` session cookie, separate CSRF cookie, `Secure` in production, `SameSite=Lax` (company and recipient) or `Strict` (admin).
- **Origin checks:** credentialed routes reject a foreign `Origin` header. CORS allows only `WEB_ORIGIN`.
- **CSRF:** mutating API calls require `X-CSRF-Token` matching the session.
- **Rate limits:** global request limiter plus authentication OTP limits keyed by client IP (loopback tests may send `X-Varyaa-Local-Client` outside production only).
- **Bodies:** default four megabyte request cap; JSON decoders use smaller per-route limits where needed.
- **Errors:** JSON errors expose `code`, `message`, and `requestId` only. Logs and responses redact database URLs, tokens, and stack traces.

Health endpoints: `GET /livez` (process up) and `GET /readyz` (database ping). Neither is rate limited.

## Frontend production build

`npm run build` resolves `@routes` to `routes.prod.tsx`, which omits demo-only company journeys. Only `VITE_*` variables are referenced from application code; secrets stay server-side.

Set `VITE_API_BASE_URL` to the public browser origin that proxies or same-hosts `/api` in production (typically the Pages site). Railway serves the API at `PUBLIC_API_ORIGIN`.

## Outstanding production dependencies

Client design approval, production deployment authorisation, verified SES domain and IAM, Razorpay KYC and live credentials, approved tax and delivery rules, persistent object storage or volume for `FILE_ROOT`, and operator backup/restore drills — see [deployment.md](deployment.md) (Phase 17B).