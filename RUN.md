# Local runbook (Windows)

Recorded tool versions from the Phase 01 workstation:

| Tool | Version |
| --- | --- |
| Node.js | v24.14.1 |
| npm | 11.12.1 |
| Go | go1.27.0 windows/amd64 |
| Docker Compose | v5.1.1 |

## One-time setup

From the repository root in PowerShell:

```powershell
cd web
npm install
npx playwright install chromium
cd ..
docker compose up -d --wait
Copy-Item .env.example .env
```

`.env` holds local connection settings (user `varyaa`, host port **5433**, databases `varyaa` and `varyaa_test`). Edit `.env` only if your published port differs. Never commit `.env`; it is ignored by Git and Cursor indexing.

PostgreSQL maps **localhost:5433** → container **5432**. Development data uses volume `varyaa_pgdata`. Do not run `docker compose down -v`.

```powershell
docker compose ps
docker compose logs postgres
```

Confirm both databases exist (no credentials printed):

```powershell
docker exec varyaa-postgres-1 psql -U varyaa -d varyaa -tAc "SELECT datname FROM pg_database WHERE datname IN ('varyaa','varyaa_test') ORDER BY 1"
```

## Validation gates

From a **fresh** PowerShell terminal at the repository root (after `Copy-Item .env.example .env`):

```powershell
node scripts/check.mjs 05 --full
node scripts/check.mjs 06 --full
```

For phases **05–18**, `scripts/check.mjs` loads `.env` automatically, sets `APP_ENV=test` for the gate run only, and applies `WEB_ORIGIN_GATE` / `VARYAA_API_ORIGIN` when present. Phases **01–04** do not require `.env`.

Equivalent wrapper (same behaviour):

```powershell
.\scripts\run-check.ps1 05 -Full
```

Earlier milestones:

```powershell
node scripts/check.mjs 04 --full
```

## Manual API and web (development)

The Go API does not read `.env` on its own. For interactive work, load `.env` into the session without echoing values:

```powershell
Get-Content .env -Encoding UTF8 | Where-Object { $_ -match '^\s*[A-Za-z_][A-Za-z0-9_]*=' -and $_ -notmatch '^\s*#' } | ForEach-Object {
  $n, $v = $_ -split '=', 2
  Set-Item -Path "Env:$($n.Trim())" -Value $v.Trim().Trim('"').Trim("'")
}
$env:APP_ENV = 'development'
```

Terminal 1 — migrations, then API:

```powershell
cd api
go run ./cmd/varyaa migrate
go run ./cmd/varyaa migrate status
go run ./cmd/varyaa
```

Terminal 2 — classic HTML frontend:

```powershell
cd web
npm install
npm run dev
```

Open http://127.0.0.1:5173/ (hash routes, e.g. `#home`, `#login/hr`). The dev server proxies `/api`, `/livez`, and `/readyz` to `VARYAA_API_ORIGIN` or `http://127.0.0.1:18080`. Design review sample data: `?review=1` on the same URL.

**Ports (do not share one port across tools):**

| Role | Port | How |
| --- | --- | --- |
| Daily development | **5173** (`VARYAA_DEV_PORT`) | `npm run dev` |
| Playwright / phase gate (web) | **5199** (`VARYAA_E2E_WEB_PORT`, `WEB_ORIGIN_GATE`) | Started and stopped by Playwright only (`reuseExistingServer` off) |
| UI screenshot capture | **5200** (`VARYAA_CAPTURE_WEB_PORT`) | `npm run capture:pre-demo` (starts/stops server) or `npm run dev:capture` + capture script |
| Daily API | **18080** (`VARYAA_API_ORIGIN`) | `cd api` then `go run ./cmd/varyaa` |
| Playwright API | **18081** (`VARYAA_E2E_API_ORIGIN`) | Started with `VARYAA_E2E_API=1`; uses `TEST_DATABASE_URL` |

## Local email and authentication

Start PostgreSQL and Mailpit:

```powershell
docker compose up -d --wait
```

Mailpit accepts SMTP on `127.0.0.1:11025` and shows captured messages at http://127.0.0.1:18025. Host ports avoid 1025 and 8025 when those are already allocated. The interfaces are bound to localhost only. Local development uses `EMAIL_PROVIDER=mailpit` and does not need AWS credentials. Production requires `EMAIL_PROVIDER=ses` and refuses Mailpit or the in-memory adapter.

Generate local secrets in PowerShell and put them in `.env`. Do not commit them:

```powershell
function New-Secret {
  $bytes = New-Object byte[] 32
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
  [Convert]::ToBase64String($bytes)
}
```

`SESSION_SECRET` and `OTP_PEPPER` are the base64 strings. `TOTP_ENCRYPTION_KEY` is a second base64 value representing 32 bytes. Placeholder values that contain `replace-with` are rejected when `APP_ENV=production`.

## Local email and authentication

Company registration and returning login use http://localhost:5173/login/company?live=1 while the dev server is running. The demo registration screen remains the page without `live=1`. Recipient sign-in is http://localhost:5173/login/recipient. After a live sign-in, company settings, team, offices, billing and branding are at http://localhost:5173/app/workspace. Admin company recovery is http://localhost:5173/internal/admin/companies. See [company.md](docs/company.md). The production build always uses the live company screen and does not include the demo role switcher.

Create the first local administrator. Set the two variables only for this command; they are not written to `.env.example`.

```powershell
$env:ADMIN_EMAIL = 'ops@varyaa.local'
$env:ADMIN_BOOTSTRAP_PASSWORD = '<12+ characters with a letter and a number>'
cd api
go run ./cmd/varyaa admin-bootstrap
```

The command prints an authenticator setup URL and eight recovery codes once. Store them outside the repository. Sign in at http://localhost:5173/internal/admin/login. That route is not linked from the public login screen. Recovery is http://localhost:5173/internal/admin/recovery and replaces the authenticator secret.

## Selection deadlines

Deadline enforcement does not depend on a browser staying open. From `api`, after the database is migrated:

```powershell
go run ./cmd/varyaa close-deadlines
```

The command is safe to run again. It marks funded unclaimed participants expired, records unused gift principal once, and does not refund anything. Admin can also close one campaign or extend a deadline at http://localhost:5173/internal/admin/participation. See [participation.md](docs/participation.md).

## Employee gift selection

Recipients sign in at http://localhost:5173/login/recipient with the work email on the funded campaign. The code arrives in local Mailpit at http://127.0.0.1:18025. After verification the browser opens http://localhost:5173/app/gifts. A link may include `?campaign=` but the page shows gifts only after the OTP matches an eligible participation.

The employee chooses one gift from the approved collection, confirms delivery, and confirms the gift. The order reference looks like `ORD-2026-001` and starts as Selected. Home addresses are stored separately from the company recipient list. Thank-you notes appear on that company's campaign participation screen. No email, WhatsApp message, or delivery OTP is sent. See [selection.md](docs/selection.md).

Load the fictional local catalogue from `api` after migrations:

```powershell
go run ./cmd/varyaa seed
```

The command is idempotent and refused when `APP_ENV=production`. Details are in [catalogue.md](docs/catalogue.md). Seed the catalogue before importing employees with a budget band such as 1500 or 2500, because those amounts must match an active band. The same seed installs fictional local pricing. Production refuses that pricing.

Payment uses the local simulator when `PAYMENT_PROVIDER` is unset. Pay now on a submitted campaign opens that simulator. It does not call Razorpay and does not need Razorpay keys. See [payments.md](docs/payments.md).

Recipients for a signed-in company are at http://localhost:5173/app/workspace/recipients. Download the CSV or Excel template there, add one person, or import a file. The upload previews errors and adds rows only after confirmation. See [recipients.md](docs/recipients.md).

Campaign drafts are at http://localhost:5173/app/workspace/campaigns. Create a draft, leave it, and open it again after refresh or a new sign-in. Duplicate leaves recipient copy off unless the checkbox is selected. See [campaigns.md](docs/campaigns.md).

`go run ./cmd/varyaa seed` also stores fictional local delivery and GST figures under `commercial_pricing` with profile `local_fixture`. It refuses that fixture in production. Without it, billing review still opens and submit returns `pricing_configuration_required`. A submitted campaign is Awaiting Payment at `/app/workspace/campaigns/{id}`. The finance link is `/pay/{token}` and does not sign anyone in. Quotation PDFs are downloaded from the campaign or that link. They are not tax invoices. Details are in [finance.md](docs/finance.md). No Razorpay call is made. Seed the catalogue before creating a campaign so occasions, bands and gifts exist.

Authentication behaviour, session lifetimes, and the future SES checklist are in [auth.md](docs/auth.md).

Schema: [schema.md](docs/schema.md). API contract: [openapi.yaml](docs/openapi.yaml).

Production build: `web/dist`; demo build: `web/dist-demo` via `npm run build:demo` in `web/`.