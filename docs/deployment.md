# Deployment operator guide (Phase 17B)

Production deployment authorisation in [DECISIONS.md](DECISIONS.md) remains **PENDING** until the owner records approval. Client design approval is also required for contractual acceptance. This guide prepares packaging and runbooks only; do not deploy from an Agent task.

See also [DEPLOY.md](DEPLOY.md) (checklist), [hardening.md](hardening.md) (Phase 17A runtime validation), [schema.md](schema.md) (migrations and rollback), [HANDOVER.md](HANDOVER.md), and [PRODUCTION_READINESS.md](PRODUCTION_READINESS.md). Production deployment authorisation is still pending.

## Architecture

| Component | Target | Artifact |
| --- | --- | --- |
| Browser app | Vercel **web** service (static) | `web/dist/` (`index.html` classic UI) |
| REST API | Vercel **api** service (container) or Railway | `api/Dockerfile` image |
| Database | Railway managed PostgreSQL | `DATABASE_URL` (server-only) |
| Private files | Railway volume or approved object storage | `FILE_ROOT` mount |

Local development is unchanged: `docker compose up`, `go run ./cmd/varyaa`, Vite on port 5173, Postgres on host **5433**.

## Required environment variables (names only)

Set via the provider secret facility. Never commit values or place secrets in Vite (`VITE_*` is public in the browser build).

| Variable | API | Notes |
| --- | --- | --- |
| `APP_ENV` | yes | `staging` or `production` |
| `PORT` | yes | Railway injects; API binds `0.0.0.0:$PORT` |
| `DATABASE_URL` | yes | Managed Postgres URL; not localhost in production |
| `WEB_ORIGIN` | yes | HTTPS app origin (e.g. `https://varyaa.com`) |
| `PUBLIC_API_ORIGIN` | yes | HTTPS API origin. Subdomain (`https://api.example.com`) **or** same host with path (`https://app.vercel.app/api`) for Vercel rewrites |
| `FILE_ROOT` | yes | **Absolute** persistent path (e.g. `/data/files`); not `var/files` |
| `SESSION_SECRET` | yes | ≥ 32 chars; rotate after handoff |
| `OTP_PEPPER` | yes | ≥ 32 chars |
| `TOTP_ENCRYPTION_KEY` | yes | Base64 32-byte key |
| `EMAIL_PROVIDER` | yes | `ses` in production |
| `AWS_REGION`, `SES_FROM` | yes | SES sender (verify domain; preserve MX/SPF/DKIM/DMARC) |
| `PAYMENT_PROVIDER` | yes | `razorpay` |
| `PAYMENT_MODE` | yes | `test` or `live` after operator signoff |
| `RAZORPAY_KEY_ID`, `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET` | yes | Server-only |
| `VITE_API_BASE_URL` | Pages only | Public HTTPS API origin (`https://api.varyaa.com`). Build via `node web/scripts/build-production.mjs` |
| `TRUSTED_WEB_ORIGINS` | yes | Optional comma-separated extra `WEB_ORIGIN` values on the **same registrable domain** |
| `RAZORPAY_HTTP` | yes | `enabled` for Razorpay network calls. Staging: Test Mode only. Production: after live sign-off |

## Railway backend

1. Create a service with **root directory** `api/`.
2. Build uses `api/Dockerfile` (multi-stage, non-root `varyaa` user).
3. `api/railway.toml` sets health check `GET /livez`, restart policy, and `preDeployCommand` `/app/varyaa migrate`.
4. Attach managed PostgreSQL; map `DATABASE_URL`.
5. Mount persistent storage at `/data/files` (or approved path) and set `FILE_ROOT=/data/files`.
6. Configure all API variables above.
7. **Order:** migration job completes → new revision receives traffic → `GET /readyz` must pass (database ping).

Migration safety: `go run ./cmd/varyaa migrate` (or container `/app/varyaa migrate`) validates **only** `DATABASE_URL` before SQL runs. Full runtime validation (`FILE_ROOT`, origin alignment) applies to `serve` and `preflight`. Advisory lock `5820190505`. Re-running is safe. The API refuses to serve if compiled migrations are missing or checksums drift (`VerifyCompatible`).

Configuration preflight (no secret values printed): `go run ./cmd/varyaa preflight` or `node scripts/release/preflight.mjs <env-template>`.

Alternative: a one-off Railway job running `/app/varyaa migrate` before deploy, instead of `preDeployCommand`, still benefits from the same lock.

## PostgreSQL

- Use a dedicated production instance; never point production at `varyaa_local` or compose volumes.
- Back up before schema changes ([schema.md](schema.md) rollback section).
- Local backup: `node scripts/ops/db-backup.mjs` (Docker `varyaa-postgres-1`, writes under `tmp/backups/postgres/`).
- Local restore **drill** (disposable DB only): `node scripts/ops/db-restore-verify.mjs tmp/backups/postgres/<file>.dump` — creates `varyaa_restore_drill_*`, verifies `schema_migrations`, drops it. Never restores over `varyaa` or `varyaa_test`.

## Vercel

**Prototype / classic UI only:** root `vercel.json` may declare only the `web` service so Preview and Production builds skip the API container. The classic HTML prototype does not call the live API on Vercel.

**Full stack:** copy `vercel.multi-service.json` over `vercel.json` after the entire `api/` tree on the remote matches a compiling checkout (including `api/middleware.go` with `RequestID`).

Root `vercel.multi-service.json` declares two services and top-level rewrites (not top-level `buildCommand` / `outputDirectory`).

| Service | Public? | Path | Build |
| --- | --- | --- | --- |
| `web` | yes (catch-all) | `/` (static `dist/`) | `npm ci` + `npm run build` in `web/` (classic HTML, **not** Vite SPA) |
| `api` | yes via rewrite | `/api/*`, `/livez`, `/readyz` | `api/Dockerfile` container |

No **service bindings** are required: the browser calls same-origin `/api/v1/…`; the Go API does not call the web service.

1. Import the repository; **root directory** = repo root.
2. **Project env (apply to the project; consumed by the `api` container at runtime):** all API variables from the table above, especially `DATABASE_URL` (external Postgres — not on Vercel), `FILE_ROOT` (absolute path writable inside the container), `SESSION_SECRET`, `OTP_PEPPER`, etc.
3. **Origins for same-domain routing:**
   - `WEB_ORIGIN` — `https://<your-deployment>.vercel.app` (no trailing slash).
   - `PUBLIC_API_ORIGIN` — `https://<your-deployment>.vercel.app/api` (required by `ValidateRuntime()`; must include the `/api` path when it shares the web host).
4. Run migrations before or with the first API deploy (`varyaa migrate` with the same env as production).
5. Routing is hash-based (`#home`, `#hr`, …); no SPA fallback required.
6. Design-review sample workspace: append `?review=1` (proto bar + local sample data).
7. Rollback: redeploy a previous Vercel deployment (web + api roll back together).

### Railway API only (alternative)

If the API stays on Railway, use a separate Vercel project or restore Edge `middleware.js` + single static `web` output — not the current `services` layout.

### Vercel via GitHub Actions (private org repo, personal Hobby)

1. **Link locally (personal scope):** `vercel link` from repo root after `vercel login`.
2. **GitHub secrets:** `VERCEL_TOKEN`, `VERCEL_ORG_ID`, `VERCEL_PROJECT_ID` from `.vercel/project.json`.
3. **Workflow:** `.github/workflows/vercel-production.yml` — `vercel pull` → `vercel build --prod` → `vercel deploy --prebuilt --prod`.
4. Configure API env vars in the Vercel dashboard before the first `vercel pull`.

Production deployment authorisation in [DECISIONS.md](DECISIONS.md) must be **APPROVED** before treating any of this as a production release.

## Cloudflare Pages (legacy SPA — superseded)

The React SPA and `_redirects` flow are removed. Use Vercel above unless you reintroduce a separate static host and equivalent `/api` proxy.

## Persistent storage (`FILE_ROOT`)

Private invoices, logos, and support attachments live on disk via `api/internal/files` (opaque 64-char hex keys, mode `0600`, directory `0700`). The path must survive container replacement:

- **Railway:** volume mount at e.g. `/data/files`; `FILE_ROOT=/data/files`.
- **Vercel container:** use an absolute path (e.g. `/data/files`) only if you attach durable storage; otherwise uploads are lost on redeploy.
- **Permissions:** container runs as user `varyaa`; mount must be writable by that uid/gid or use a compatible volume policy.

Local file backup: `node scripts/ops/files-backup.mjs` (archives `FILE_ROOT` under `tmp/backups/files/` with a SHA-256 manifest). Disposable drill, which does not use the developer file root: `node scripts/ops/file-restore-verify.mjs`. Database dump and isolated restore: `node scripts/ops/db-backup.mjs` then `node scripts/ops/db-restore-verify.mjs <dump>`. The restore creates `varyaa_restore_drill_*` and drops it. It refuses `varyaa` and `varyaa_test`.

## Deployment sequence

1. Record production deployment authorisation and client acceptance when applicable.
2. Back up database and `FILE_ROOT`.
3. Apply migrations (`varyaa migrate`) on production once per release (locked).
4. Deploy API revision; confirm `GET /livez` and `GET /readyz`.
5. Deploy Pages build; spot-check deep links (`/how`, `/login/help`).
6. Post-deploy: credentialed CORS from `WEB_ORIGIN`, finance token redaction, mobile login (staging origins per DEPLOY).

## Health checks

| Endpoint | Meaning |
| --- | --- |
| `GET /livez` | Process up (`ok`) |
| `GET /readyz` | Database ping (`ok` or `503`) |

Probes are not rate limited.

## Rollback and recovery

- **Bad API build:** revert Railway to previous image; ensure migrations already applied are backward-compatible (expand/migrate/contract). Do not run destructive down migrations.
- **Failed migration:** transaction rolled back; fix SQL or DB state, re-run `migrate`, confirm `migrate status`, then redeploy.
- **Committed migration to undo:** restore backup into a **separate** database, verify data, author a forward migration; never drop production data automatically.
- **File loss:** restore from file archive to a **new** mount; reconcile `file_metadata` counts and spot-check checksums.

## Local container smoke (optional)

Does not modify development volumes except optional `varyaa_smoke_files`:

```powershell
docker compose -f compose.yaml -f compose.smoke.yaml --profile smoke up -d --wait --build
curl http://127.0.0.1:19090/livez
curl http://127.0.0.1:19090/readyz
docker compose -f compose.yaml -f compose.smoke.yaml --profile smoke stop api-smoke
docker compose -f compose.yaml -f compose.smoke.yaml --profile smoke rm -f api-smoke
```

Avoid `docker compose ... down` for the smoke stack — it also stops the shared Postgres service. Do not use `docker compose down -v`.

## Outstanding operator responsibilities

- Production deployment authorisation and client design approval ([DECISIONS.md](DECISIONS.md)).
- Domain DNS, TLS, Cloudflare and Railway billing.
- SES domain verification, Razorpay KYC and live credentials after signoff.
- Approved tax, delivery, catalogue, areas, branding, legal copy.
- Daily backup retention (proposed 30 days — cost approval pending).
- Staging origin cookie/CSRF rehearsal before production cutover.
