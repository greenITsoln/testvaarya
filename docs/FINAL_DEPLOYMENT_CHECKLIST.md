# Final deployment checklist

Audit date: 2026-12-27. Do not deploy from this checklist. Production deployment authorisation is PENDING.

## Remaining development work

No missing phase 01–18 feature was found in the approved build scope. Work that is still required before a real environment can function:

- Same-site API access for `SameSite=Lax` session cookies. The Pages output has no `/api` proxy.
- Confirm or change production migrate so it does not require a writable `FILE_ROOT` before SQL runs (`api/cmd/varyaa/main.go`).
- Record `RAZORPAY_HTTP` in the operator secret list. Leave it unset until a provider call is authorised.
- Resolve GAP-014 if directory addresses must stay hidden from HR.
- Do not add delivery OTP, payment email, WhatsApp API, or GST e-invoicing unless the client reopens those decisions.

## Required infrastructure

| Item | Status |
|---|---|
| Cloudflare Pages project, Node 22, `web/` root, `npm ci`, `npm run build`, publish `dist` only | Not created |
| `web/public/_redirects` SPA fallback | In the repo. Not deployed |
| Railway service, root `api/`, `api/Dockerfile`, non-root user, `PORT` | Not created |
| `api/railway.toml` health `/livez`, pre-deploy `/app/varyaa migrate` | In the repo. Not deployed |
| Managed PostgreSQL, not localhost, not `varyaa_local` | Not created |
| Persistent volume for `FILE_ROOT` (example `/data/files`), writable by user `varyaa` | Not created |
| DNS and TLS for the app origin and the API origin | Not created |
| AWS SES domain, IAM, sandbox exit | Not done |
| Razorpay account, webhook URL, Test Mode then live | Not done |
| Log drain, error alerts, spend alerts | Not done |
| Daily backup retention | Proposed 30 days. Cost not approved |

## Environment variables

Values are not listed. `.env.example` holds local placeholders only.

| Variable | Purpose | Required | Side | Where | Status |
|---|---|---|---|---|---|
| `APP_ENV` | `development`, `test`, or `production` | Required | API | All | Local file present. Production value unverified |
| `PORT` | Listen port. Railway injects it | Required in production | API | All | Local process uses 18080 because 8080 is taken |
| `DATABASE_URL` | Postgres URL | Required | API | All | Local configured. Production missing |
| `TEST_DATABASE_URL` | Integration database ending in `_test` | Required for tests | API | Development | Local name only. Not inspected for secrets |
| `WEB_ORIGIN` | Browser origin for CORS and cookies | Required | API | All | Local configured. Production missing |
| `PUBLIC_API_ORIGIN` | HTTPS API origin. Must differ from `WEB_ORIGIN` | Required in production | API | Production | Missing |
| `FILE_ROOT` | Private file directory | Required in production, absolute | API | All | Local `var/files` is correct for development and rejected in production |
| `SESSION_SECRET` | Session HMAC, at least 32 characters | Required | API | All | Local placeholder must be replaced before production |
| `OTP_PEPPER` | OTP hash pepper, at least 32 characters | Required | API | All | Local placeholder must be replaced |
| `TOTP_ENCRYPTION_KEY` | Base64 32-byte admin TOTP key | Required | API | All | Local sample must be replaced |
| `EMAIL_PROVIDER` | `mailpit`, `memory`, or `ses` | Required | API | All | Local `mailpit`. Production must be `ses` |
| `SMTP_HOST` | Mailpit host | Required for Mailpit | API | Development | Configured locally |
| `SMTP_PORT` | Mailpit port | Required for Mailpit | API | Development | Local compose maps 11025 |
| `SMTP_FROM` | Local sender | Required for Mailpit | API | Development | Configured locally |
| `AWS_REGION` | SES region | Required in production | API | Production | Name reserved. Sending unverified |
| `SES_FROM` | Verified SES sender | Required in production | API | Production | Unverified |
| `PAYMENT_PROVIDER` | `simulator` or `fixture` locally; `razorpay` in production | Required in production | API | All | Local default simulator. Production missing |
| `PAYMENT_MODE` | `local`, `test`, or `live` | Required with Razorpay | API | All | Unset locally means `local` |
| `RAZORPAY_KEY_ID` | Public key id. Prefix must match mode | Required with Razorpay | API | Production | Missing. Server only |
| `RAZORPAY_KEY_SECRET` | Orders API secret | Required with Razorpay | API | Production | Missing. Server only |
| `RAZORPAY_WEBHOOK_SECRET` | Webhook HMAC | Required with Razorpay | API | Production | Missing. Server only |
| `RAZORPAY_ACCOUNT_ID` | Account id | Required with Razorpay | API | Production | Missing |
| `RAZORPAY_HTTP` | `enabled` allows `api.razorpay.com` | Required for a real charge. Refused outside production | API | Production | Unset. Orders fail closed without it |
| `VITE_API_BASE_URL` | Public browser API base | Required for the build | Frontend | All | Public by design. Local Vite origin. Production URL not chosen |
| `VARYAA_API_ORIGIN` | Vite dev proxy target | Optional | Frontend dev | Development | Default `127.0.0.1:8080` does not match the API on 18080 |
| `WEB_ORIGIN_GATE` | Playwright origin | Optional | Test | Development | Documented as port 5199. Not listening now |
| `SERVICE_PINS` | Local PIN fixture | Optional | API | Development | Not a client-approved area list |
| `VARYAA_DEMO_ADAPTER` | Demo adapter | Test only | API | Test | Rejected unless `APP_ENV=test` |

Commercial rates are database settings, not env vars. Production must not use profile `local_fixture`.

## Client decisions still open

- Design approval, including headline versus `docs/scope/copy8.md`, logo print, and trademark.
- Legal and privacy wording.
- GST, delivery charges, rounding, mixed rates, and unused amounts.
- Invoice-number uniqueness boundary.
- Serviceable PIN areas and catalogue rights.
- Whether HR may store a directory address (GAP-014).
- Item 25 payment email. Leave held unless reopened.
- Item 16 delivery OTP. Leave excluded unless reopened.
- Backup retention cost.
- Production deployment authorisation.

## Third-party credentials

SES, Razorpay Test Mode, and Razorpay live are not in this tree and were not requested from the vendors. Live keys wait for a separate sign-off after Test Mode. No payment was created.

## Deployment sequence

Use only after GAP-001 and a staging pass.

1. Back up the target database and file volume.
2. Set every production variable, including a persistent `FILE_ROOT` and `PUBLIC_API_ORIGIN`.
3. Run `/app/varyaa migrate` once. The advisory lock allows a second runner to wait.
4. Deploy the API. Require `GET /livez` and `GET /readyz`.
5. Deploy Pages `dist` only. Confirm `/how` and `/login/help` refresh as the SPA.
6. Prove login cookies from the real staging origin.
7. Send one SES OTP to an approved mailbox.
8. Store the approved pricing profile. Confirm a quote no longer returns `pricing_configuration_required`.
9. Razorpay Test Mode only: one order, one signed webhook, one duplicate event, one failed payment. Then stop.
10. Production cutover is a new decision, not an automatic promotion of staging.

## Migration and backup

- Command: `go run ./cmd/varyaa migrate` or container `/app/varyaa migrate`.
- Status: `go run ./cmd/varyaa migrate status`.
- Lock key: `5820190505`.
- Failed file rolls back. Applied versions are not deleted by a later failure.
- Local dump: `node scripts/ops/db-backup.mjs`.
- Disposable restore: `node scripts/ops/db-restore-verify.mjs`. It refuses `varyaa` and `varyaa_test`.
- Files: `node scripts/ops/files-backup.mjs` and `node scripts/ops/file-restore-verify.mjs`.
- Do not run `docker compose down -v`.

This audit applied migrations 014, 015, and 016 to the local `varyaa` database because the API refused to start. Row count is 16. No data was deleted.

## Staging acceptance tests

- UAT-01 through UAT-12 on staging origins with fictional data.
- Cookie and CSRF from the real app host on desktop and a phone-width browser.
- Company A cannot read company B recipients, invoices, or orders.
- Recipient payload has no paise, GST, or procurement fields.
- HR order export has no private delivery address.
- Quote rejects a tampered browser total.
- Two gifts per band enforced when the UI check is skipped.
- Second gift confirm does not create a second order.
- Simulator must be absent. Test Mode Razorpay only.
- Invoice number trim, duplicate reject, and cross-company download deny.
- Deep link refresh for `/how`, `/login/company`, and `/internal/admin/login`.
- Redeploy the API and confirm logo and invoice files are still readable.
- Load near 100 users. Record error rate. The local 24-call check does not count.

## Production verification

- Authorisation line is APPROVED and dated.
- Design approval is APPROVED and dated.
- Pricing profile is `approved`.
- `GET /readyz` is ok. Database host is not localhost.
- SES OTP arrives. No campaign mail is sent.
- Razorpay live is off until the Test Mode record is accepted.
- Backups are scheduled. A restore into a separate database has been timed.
- Secrets are not in the Pages bundle. Search `dist` for key secrets before publish.
- Rollback image is identified before traffic moves.

## Rollback prerequisites

- Previous API image that understands the current schema.
- Pages build that matches that API.
- Database backup taken before the migration.
- File archive taken before the deploy.
- No automatic down migration and no restore over the live database.
- A failed migration is retried after the SQL or data error is fixed.
- A committed migration is corrected with a forward migration.

## Go-live approval checklist

- [ ] GAP-001 production authorisation recorded.
- [ ] GAP-002 client design approval recorded.
- [ ] GAP-003 pricing stored as `approved`.
- [ ] GAP-005 staging cookie test passed.
- [ ] GAP-006 infrastructure exists and is isolated from local Docker.
- [ ] GAP-007 UAT actual results accepted.
- [ ] GAP-008 backup and a separate restore succeeded.
- [ ] GAP-009 staging load recorded.
- [ ] GAP-010 one SES OTP succeeded.
- [ ] GAP-011 migrate succeeded on the staging volume.
- [ ] GAP-004 Test Mode payment and duplicate webhook succeeded.
- [ ] Live Razorpay still disabled until a further written sign-off.
- [ ] GAP-014 address decision recorded.
- [ ] GAP-015 legal text accepted.
- [ ] Item 16 and item 25 still excluded or explicitly reopened.
- [ ] Operator names the release build, the rollback image, and the on-call contact.

Until those boxes are checked, the verdicts in `docs/FINAL_RELEASE_AUDIT.md` stand: staging NO-GO, production NO-GO, live payment NO-GO, client handover NO-GO.
