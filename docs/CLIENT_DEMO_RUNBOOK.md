# Client demonstration runbook (local)

Local only. Do not use production credentials. Demo OTP values are synthetic and must not be recorded in client-facing notes.

## Prerequisites

```powershell
cd D:\Projects\Varyaa
docker compose up -d --wait
Copy-Item .env.example .env -ErrorAction SilentlyContinue
cd api
$env:PORT="18080"
go run ./cmd/varyaa
```

Second terminal — **normal development** (port **5173**, proxies `/api` to **18080** via `VARYAA_API_ORIGIN` in `.env`):

```powershell
cd D:\Projects\Varyaa\web
npm run dev
```

Third terminal only when you need **Playwright** or **UI capture** (do not use 5173 for E2E; Playwright starts its own stack on **5199** / **18081** when `node scripts/check.mjs` runs):

```powershell
cd D:\Projects\Varyaa\web
$env:VARYAA_E2E_WEB_PORT="5199"
npm run dev
```

Optional UI screenshot capture (isolated from dev and Playwright):

```powershell
cd D:\Projects\Varyaa\web
npm run dev:capture
# second shell: node scripts/pre-demo-capture.mjs
```

Mailpit (live recipient OTP): http://127.0.0.1:18025

## Working URLs

| Purpose | URL |
| --- | --- |
| Development UI | http://127.0.0.1:5173/ |
| Development API (direct) | http://127.0.0.1:18080/livez |
| Playwright / gate UI | http://127.0.0.1:5199/ |
| Playwright API | http://127.0.0.1:18081/livez |
| Screenshot capture UI | http://127.0.0.1:5200/ |
| Demo build entry | http://127.0.0.1:5173/demo.html (dev) or **5199** when using the E2E dev server |
| Company demo auth | `/login/company` on the UI origin above |
| Company live auth | `/login/company?live=1` |
| Employee demo | `/app/demo/employee` |
| Admin | `/internal/admin/login` |
| Visual evidence | `artifacts/pre-demo/comparison/` (reference vs current) |

**Configuration:** `.env.example` sets `WEB_ORIGIN=http://127.0.0.1:5173`, `VITE_API_BASE_URL=http://localhost:5173`, and `VARYAA_API_ORIGIN=http://127.0.0.1:18080` so the browser stays on the Vite origin and cookies remain first-party. Playwright uses `WEB_ORIGIN_GATE=http://127.0.0.1:5199` and `VARYAA_E2E_API_ORIGIN=http://127.0.0.1:18081`. Do not overwrite an existing `.env`; merge missing keys from `.env.example`.

## Demo vs API-backed

| Journey | Data |
| --- | --- |
| Public site, demo company wizard, demo employee (`/app/demo/employee`) | Isolated `sessionStorage` demo session |
| Live company (`/login/company?live=1`), recipient login, admin queues | PostgreSQL + API on **18080** (dev) or **18081** (Playwright) |
| Simulated Razorpay | In-app simulator only; no provider calls |

## Fictional demo data

- Company demo OTP: in-app demo field (standard demo code in the application).
- Employee demo: `person1@example.com` on `/app/demo/employee`.
- Catalogue slug: `lucknow-treats-trio`.

## Demo sequence

| Step | Role | Navigate | Demonstrate | Expected result |
| ---: | --- | --- | --- | --- |
| 1 | Public | `/` | Hero, CTAs | Homepage |
| 2 | Public | `/gifts` | Filters | Catalogue |
| 3 | Public | `/gifts/lucknow-treats-trio` | Detail | No cart |
| 4 | Company | `/login/company` | Register + OTP | `/app/company` |
| 5 | Company | `/app/company` | Checklist / dashboard | Shell |
| 6 | Company | Live: `/app/workspace/recipients` | Import | API + Mailpit |
| 7–10 | Company | Wizard → payment simulator | Steps + launch | Live demo session |
| 11–13 | Recipient | Demo employee or live login | Choose → confirm | Timeline |
| 14 | HR | Live thank-you | Only with API-backed selection | |
| 15–17 | Admin | overview, orders, support | Filters | Dev may bypass TOTP locally |
| 18 | Admin | Finance / invoices | Upload | Needs funded live campaign |

## Role switching

- **Demo:** demo role bar on `demo.html` or dev shell.
- **Live:** separate browser profiles per role.

## Known limitations

- Client design approval **PENDING** (`docs/DECISIONS.md`).
- Many MAP dispositions remain **UNVERIFIED** in `docs/FINAL_UI_AUDIT.md`.
- No real WhatsApp, production email, Razorpay capture, or deploy.
- Cross-role on one **live** campaign needs API + payment simulator; demo path uses isolated JSON.

## Safe fallbacks

- API offline: public + demo company + demo employee + admin pages that do not call API.
- Comparisons: `artifacts/pre-demo/comparison/`.
- OTP failure: refresh `/login/company`.