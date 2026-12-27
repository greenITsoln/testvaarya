# Developer handover

Local only until production deployment authorisation is recorded. Secrets stay in `.env` or the host secret store. `.env.example` lists names, not live values.

## Install and start

Required software recorded on the Phase 01 workstation: Node.js 24, npm 11, Go 1.25 or the version in `api/go.mod`, Docker Compose. Steps and ports are in `RUN.md`. Postgres is published on **5433**. Do not run `docker compose down -v`.

```powershell
docker compose up -d --wait
cd api
go run ./cmd/varyaa migrate
go run ./cmd/varyaa seed
go run ./cmd/varyaa
cd ..\web
npm install
npm run dev
```

The API reads `DATABASE_URL`. The web app reads `VITE_API_BASE_URL`. Mailpit is `127.0.0.1:18025`. Payment in local development is the simulator.

## Migrations

`go run ./cmd/varyaa migrate` applies `api/internal/db/migrations`. `migrate status` lists them. Rollback rules are in `docs/schema.md`. Do not delete the development volume to undo a migration.

## Tests

From the repository root, with `.env` present:

```powershell
node scripts/check.mjs 00
node scripts/check.mjs 18 --full
```

`18 --full` is the release gate. It is not a production approval. Phase folders are `web/e2e/p01` through `web/e2e/p18`. Integration tests need `APP_ENV=test` and `TEST_DATABASE_URL` ending in `_test`.

## Deploy, backup, restore

Follow `docs/deployment.md` only after authorisation. Sequence: backup, migrate, API, Pages, probes. Rollback is a previous API image plus a forward migration if a schema change already committed.

```powershell
node scripts/ops/db-backup.mjs
node scripts/ops/db-restore-verify.mjs tmp\backups\postgres\<dump>
node scripts/ops/files-backup.mjs
node scripts/ops/file-restore-verify.mjs
```

Point `DATABASE_URL` at the database you intend to dump. The restore command refuses `varyaa` and `varyaa_test`.

## Troubleshooting

- `/readyz` is 503 when Postgres is down.
- Login codes are in Mailpit, not in API logs.
- A company logout that returns to a logged-in shell is a stale CSRF token. Session reads must keep the sealed token.
- Submit returns `pricing_configuration_required` when commercial pricing is unconfigured.
- Production startup rejects `local_fixture`, Mailpit, and a localhost database.

## Limitations

GST, delivery rates, unused amounts, and the invoice-number boundary are not approved. Item 25 payment email and item 16 delivery OTP are not implemented. Manual invites do not send mail. There is no rider portal, WhatsApp Business API, or live Razorpay call in this tree. Staging capacity is not measured.

## Operator duties still open

See `docs/PRODUCTION_READINESS.md` and `docs/UAT.md`. The operator owns DNS, Railway, Cloudflare, SES, Razorpay, backups, and the production restore. The client owns design approval, legal copy, tax policy, and catalogue rights.
