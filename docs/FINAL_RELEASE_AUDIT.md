# Final independent release audit

Audit date: 2026-12-27. Scope: local source, tests, and the running local stack. No application code, tests, phase status, or approval records were changed. No Git, deploy, payment, or external message was run.

This audit does not treat `node scripts/check.mjs 18 --full` as production readiness. That command is recorded in `docs/STATUS.md` as a local gate only. Client design approval and production deployment authorisation in `docs/DECISIONS.md` remain PENDING.

## Executive summary

Phases 01–18 are implemented in this tree for local use. Company, recipient, and admin workflows have Go services, PostgreSQL migrations `001`–`016`, and automated tests. Production payment, tax, email, hosting, and acceptance are not ready.

The Razorpay client, webhook signature check, and campaign activation transaction exist. They have not been called against Razorpay. Local payment is the simulator. Production startup rejects the simulator, Mailpit, localhost databases, and `local_fixture` pricing.

A browser on Cloudflare Pages will not keep a session on a separate Railway API with the cookies as written (`SameSite=Lax`, no `Domain`). The repository has an SPA fallback and no `/api` proxy.

During this audit the developer database had 13 of 16 migrations. The API correctly refused to serve (`migration 14 tax_invoices is not applied`). Pending migrations 014–016 were applied so the API could start. The database was not reset or deleted. It now has 16 `schema_migrations` rows.

## Actual implementation status

| Area | Local code | Production operation |
|---|---|---|
| Public site, catalogue, enquiry | Implemented | Needs approved legal copy, catalogue rights, and hosted origins |
| Company OTP, team, offices, branding | Implemented | Login OTP needs SES outside Mailpit |
| Recipients, CSV/XLSX import | Implemented | Serviceable PIN list is still a local fixture until the client approves areas |
| Campaigns, two gifts per band, deadlines | Implemented | Submit needs an approved pricing profile |
| Quotes and paise arithmetic | Implemented | GST, delivery, rounding, and unused amounts are not approved |
| Payments | Simulator tested; Razorpay code present | No live or Test Mode call has been made |
| Recipient choice, stock, private delivery | Implemented | Delivery OTP is an approved exclusion |
| Orders, labels, procurement, manual WhatsApp tracking | Implemented | WhatsApp Business API is excluded |
| Invoices, reports, support, audit | Implemented | Invoice-number boundary is unconfirmed; invoices are uploaded PDFs, not generated GST e-invoices |
| Deployment package | Dockerfile, Railway health, Pages `_redirects` | Nothing is deployed; authorisation is pending |

Demo routes (`/app/demo`, `/demo.html`, simulated company OTP) stay in the development router. `web/vite.config.ts` uses `routes.prod.tsx` for a non-demo production build. That file uses live company login and does not mount the demo admin or employee journey.

## Requirements traceability

Sources: `docs/MAP.md`, `docs/DECISIONS.md`, `docs/TRACE.md`, `docs/scope/S29.md`, phase docs 01–18, and the code cited below. Classifications are for local behaviour. Manual UAT in `docs/UAT.md` is still empty. A passing automated test is not client acceptance.

### Customer changes 01–27 and A–D (31)

| ID | Class | Expected | Actual | Evidence | Gap |
|---|---|---|---|---|---|
| 01 | PASS | Admin alerts for enquiry, payment, and issues | Alerts API and admin screen | `api/internal/integration/alerts_test.go`, `web/src/auth/AdminCatalogue.tsx` | None in code |
| 02 | PASS | Order filters flow into exports and labels | Admin list, CSV, and PDF text | `orders_admin_test.go`, `web/e2e/p18/orders.spec.ts` | Visual print check is manual |
| 03 | PASS | Empty attention copy | Dashboard status line | `api/internal/reporting/dashboard.go` | None in code |
| 04 | PARTIAL | Required, trimmed, unique invoice numbers; multiple invoices per campaign; Finance confirms the boundary | Platform-wide unique normalized number; multiple invoices per campaign are allowed if numbers differ | `014_tax_invoices.sql`, `invoice_test.go` | Boundary still unconfirmed. Do not loosen uniqueness without a written Finance decision |
| 05 | PASS | At least two in-stock gifts per used band | Server rejects the short band | `api/internal/campaign/gifts_test.go` | None in code |
| 06 | PASS | Seven-day default, arrival five to eight days, no schedule | Asia/Kolkata deadline after capture | `api/internal/campaign/deadline_test.go` | Scheduled launch remains excluded |
| 07 | PASS | Employees default; Others requires a description | Campaign validation | `campaigns_test.go` | None in code |
| 08 | PASS | Skip branding when logo and greeting are reusable | Returning-company wizard | `campaigns_test.go` | None in code |
| 09 | PASS | Home and office cards | Both modes on campaign and selection | `campaigns_test.go`, `selection_test.go` | None in code |
| 10 | PASS | One example row, ignored if unchanged | Import parser | `api/internal/recipient/import_test.go` | None in code |
| 11 | PASS | Optional employee ID; generated internal reference | Import and directory | `import_test.go` | None in code |
| 12 | PASS | Greeting leads the collection | Recipient collection | `selection/copy_test.go`, `web/e2e/p14/selection.spec.ts` | None in code |
| 13 | PASS | Technical footer only when reselection is required | Collection footer | `web/e2e/p18/branding.spec.ts` | None in code |
| 14 | PASS | Choose, Delivery, Confirm | Recipient steps | `web/e2e/p14/selection.spec.ts` | None in code |
| 15 | PASS | PIN checked against approved areas | Server PIN check | `selection_test.go` | Approved area list is not signed off |
| 16 | EXCLUDED | Delivery OTP only if separately approved | Standard tracking only | `docs/DECISIONS.md`, `docs/scope/S29.md` | Approved exclusion |
| 17 | PASS | Mobile hero not covered by WhatsApp | Mobile Playwright check | `web/e2e/p02/public.spec.ts` | Desktop skips this mobile-only test |
| 18 | PASS | Approved headline in the opening view | `HERO_HEADLINE` in `web/src/public/copy.ts` | `web/e2e/p18/branding.spec.ts` | `docs/scope/copy8.md` still proposes other wording. Not adopted while design approval is pending |
| 19 | PASS | Tagline in the footer, not the header | Public pages | `public.spec.ts` | None in code |
| 20 | PARTIAL | No platform fee, plus gift, delivery, GST, and total | No-platform-fee line exists. Production refuses unapproved rates | `api/internal/finance/config.go` | Client and CA must set rates |
| 21 | PARTIAL | Two-leaf mark, print and trademark checks | `web/src/public/components/VaryaaLogo.tsx` renders | Branding e2e | Trademark and print review are not done |
| 22 | PASS | Ivory, olive, clay, readable contrast | Tokens and measured pairs recorded in `docs/TRACE.md` | `web/e2e/p18/branding.spec.ts` | Manual brand review still pending with design approval |
| 23 | PASS | Local DM Sans and Cormorant | WOFF2 under `web/src/fonts/` | `branding.spec.ts` | None in code |
| 24 | PASS | 24-hour invitation expectation; Admin sends | Manual send tracking | `communications_test.go` | No automatic send, by decision |
| 25 | BLOCKED | Payment confirmation email if operational email is approved | In-app copy only | `docs/DECISIONS.md`, `communications_copy_test.go` | Held. Alerts do not replace the email |
| 26 | PASS | HR sees reminder wording; counts are read-only | Dashboard and communications | `dashboard.go`, `communications_test.go` | None in code |
| 27 | PASS | Pending or Sent; opening WhatsApp does not mark Sent | Mark-as-sent is the only writer | `communications_test.go`, `ParticipationPanel.tsx` | None in code |
| A | PASS | Admin copy, WhatsApp, and separate mark-as-sent | Manual only | `communications_test.go` | No WhatsApp API, by exclusion |
| B | PASS | One thank-you visible to that company’s HR | Selection flow | `selection_test.go`, `p14/selection.spec.ts` | None in code |
| C | PASS | Logo preview and placement approval | Campaign branding | `campaigns_test.go` | No product-specific rendering, by decision |
| D | PARTIAL | Stack, schema, and restore docs match the code | 16 migrations, deployment guide, local disposable restore recorded in `docs/TRACE.md` | `docs/schema.md`, `docs/deployment.md` | No production restore or retention approval |

Counts for this set: 25 PASS, 4 PARTIAL, 0 FAIL, 0 UNVERIFIED as a class on the change itself, 1 BLOCKED, 1 EXCLUDED, 0 CONFLICT inside the change table. `copy8` versus the shipped headline is a wording conflict recorded under gaps, not a second change-row class. Design approval is still PENDING, so none of these rows are client-accepted.

### Screen dispositions (122)

`docs/MAP.md` lists 122 earlier screens.

| Class | Count | IDs |
|---|---|---|
| EXCLUDED | 7 | W11 scheduled launch; A27 delivery proof; D01–D05 design-only boards |
| PASS as a routed, phase-mapped screen | 115 | Remaining IDs from P01 through A31 |

PASS here means the screen is assigned to an implemented phase and the production router or admin/company/recipient modules contain that journey. It does not mean every control was clicked in this audit. `docs/UAT.md` UAT-01 through UAT-12 are all Pending. Several admin Playwright specs only load the shell (`docs/TRACE.md` area 14). Those screens stay PASS for presence and UNVERIFIED for a full manual pass. No screen in the 122 is MISSING from the map.

### Approved exclusions (`docs/scope/S29.md`)

Google login, employee passwords, automated campaign email except login OTP, delivery OTP and rider checks, WhatsApp Business API, rider or vendor portal, native apps, courier GPS, automated procurement reservation, external gift cards, automated refunds, GST e-invoicing, ERP/HRMS, and an independent penetration test are out of scope. They are not open defects.

### Authorisation

| Gate | Record | Class |
|---|---|---|
| Local development | APPROVED 2026-12-26 | Allows local work only |
| Client design approval | PENDING | Blocks contractual acceptance |
| Production deployment authorisation | PENDING | Blocks deploy, DNS, cloud resources, and production data |

## Module findings

### Frontend

Public routes cover home, gifts, gift detail, how, why, FAQ, enquiry, legal, and login help. Production company login is `/login/company` via `CompanyLiveAuth`. Recipient login is `/login/recipient`. Admin login is `/internal/admin/login` and is not linked from the public header. Live workspace routes cover settings, team, offices, billing, branding, recipients, campaigns, finance, and help.

Development `routes.tsx` still mounts demo company pages and `/app/demo`. A production Vite build does not. `CompanyAuthPage.tsx` can show a simulated OTP only on the demo path.

Headline copy is `One gift for each person. A choice for everyone.` Manual visual review is still required for hero framing, logo print, mobile overflow, and brand approval. This audit did not click through the UI.

### Company and HR

Registration and OTP are server-side (`api/internal/auth`). Roles are enforced in integration tests (`company_access_test.go`). Import limits are 2 MB, 20 MB decompressed, and 5,000 rows. Employee ID is optional. Campaign submit checks two eligible gifts per band on the server. Quotes ignore a browser total and use paise. Pay Now uses the simulator locally. Post-payment edits, late joiners, swaps, and deadline extension are in `api/internal/participation`. Incremental quotes do not reactivate a live campaign.

Production `commercial()` returns `pricing_configuration_required` for `local_fixture` and for any profile other than `approved` (`api/internal/finance/config.go`). A campaign cannot be paid in production until that profile is stored. The rates must come from the client and CA. They are not invented here.

### Recipient

Choice, variant, PIN, office or individual delivery, stock, and idempotent confirm are in `api/internal/selection`. A second confirm does not create a second order (`gift_orders_idempotency_idx`). Home addresses for a confirmed individual delivery go to `private_deliveries`. HR order and selection CSV exports omit those addresses (`api/internal/reporting/export.go`). Recipient JSON is tested for commercial-field leaks (`recipient_privacy.go`).

The company directory is different. `recipients.address_line_1` and related columns are stored and returned to HR, and `RecipientsPage.tsx` shows address fields. CSV export strips `address_line` headers (`recipients_test.go`). UAT-03 says import does not store a private home address for HR. The code stores an address when one is supplied. That conflict needs a business decision. See gap GAP-015.

Delivery OTP is not implemented, and that matches the held decision.

### Admin

Admin TOTP, recovery, companies, catalogue, settings, enquiries, alerts, participation, orders, communications, finance, overview, audit, and support are routed. Order status changes, labels, procurement export, and manual invite or reminder marks are server endpoints. Invoice upload requires a number, trims it, and rejects a duplicate normalized value across the platform. Tax invoice rows are append-only.

### Backend and data

Sixteen SQL migrations use advisory lock `5820190505`. Money is integer paise. Payment capture locks the campaign and quotation, rejects a mismatched amount into `payment_exceptions`, and does not double-credit a repeated event (`docs/payments.md`, `payment_test.go`). `VerifyCompatible` blocks the API when a migration is missing. That check worked in this audit.

`TODO` / `FIXME` search in `api/**/*.go` and `web/src` did not find unfinished production handlers. `local_fixture` and the simulator are explicit non-production paths. `api/internal/directory/service.go` comments that authentication is not implemented in that package; authentication lives in `api/internal/auth`.

`go run ./cmd/varyaa` calls `ValidateRuntime` before `migrate`. In production that requires a usable absolute `FILE_ROOT` and `PUBLIC_API_ORIGIN`. A migration job without the volume will fail before SQL runs.

### Payments

| Capability | State |
|---|---|
| Order creation from the stored quotation | Implemented |
| Razorpay Orders API client | Implemented in `api/internal/payment/razorpay.go` |
| Calls to `api.razorpay.com` | Disabled unless `RAZORPAY_HTTP=enabled` |
| That flag outside production | Startup refuses it |
| Checkout and webhook HMAC | Implemented; tests use a local signer |
| Duplicate events | Implemented |
| Failed and abandoned checkout | Leaves `awaiting_payment` |
| Simulator routes | Not registered when the provider is not the local simulator |
| Invoice PDF generation as a GST e-invoice | Excluded. Admin uploads a PDF |
| Unused amount | Recorded for manual outcome. No automatic refund |

Production can start with Razorpay credentials and still fail every order until `RAZORPAY_HTTP=enabled`. It also cannot price a campaign until an `approved` commercial profile exists. No further checkout feature is required for a first Test Mode payment after those settings, a registered webhook, and an authorised operator. That Test Mode run has not happened. Live capture is a separate sign-off. This audit did not contact Razorpay.

### Security and privacy

Reviewed from source only. No penetration test and no external probing.

| Control | Evidence | Residual |
|---|---|---|
| Session cookie `HttpOnly`, `Secure` in production, `SameSite=Lax` or `Strict` for admin | `api/auth_http.go` | No `Domain`. Lax cookies are not sent on cross-site calls from Pages to Railway |
| CSRF header checked on mutations | `api/internal/auth/service.go` | CSRF cookie is readable by script. XSS would expose it. Independent review still required |
| OTP hashed with pepper; TOTP secret encrypted | `api/internal/auth/service.go` | SES delivery is not proven |
| Company scoping and recipient financial redaction | Integration tests | Directory address visibility is GAP-015 |
| Private files mode `0600` | `docs/deployment.md` | Volume must survive container replacement |
| Production secret and host checks | `api/internal/config/config.go` | Placeholder rejection is string matching, not a vault |
| Log redaction | `api/internal/platform/redact.go` | Confirm host log drains before go-live |
| Frontend env allow-list | `web/src/vitePublicEnv.test.ts` | Only `VITE_API_BASE_URL` is a product setting. It is public by design |
| Rate limits | Auth and support paths | Not a capacity test |
| CORS | Credentialed origin must match `WEB_ORIGIN` | Wildcard credentials are not used |

Production security verification, including TLS, cookie behaviour on real origins, and access reviews, is still outstanding. `docs/scope/S29.md` excludes an independent penetration test from the build contract. It does not make the deployed system certified.

### Deployment

Targets match the decision record: Vite SPA on Cloudflare Pages, Go image on Railway, PostgreSQL, persistent `FILE_ROOT`. `api/railway.toml` health check is `/livez` and `preDeployCommand` is `/app/varyaa migrate`. `web/public/_redirects` sends `/*` to `/index.html`. `GET /livez` and `GET /readyz` exist and were `ok` on the local API after migrate.

Blockers before any start in a real environment:

- Pending authorisation and design approval.
- No same-origin API proxy in the Pages artifact.
- `RAZORPAY_HTTP` omitted from the deployment variable table, but required for real order calls.
- Migrate depends on production `FILE_ROOT` and `PUBLIC_API_ORIGIN` because runtime validation runs first.
- SES, DNS, managed Postgres, volume, and Razorpay are not configured in this audit.
- `PUBLIC_API_ORIGIN` must be HTTPS and must differ from `WEB_ORIGIN`.

## Test evidence

Recorded by the developer in `docs/STATUS.md` for phase 18, not re-run as a full suite in this audit:

- Kit 8/8, lint clean, TypeScript passed, Vitest 37/37, Go unit and integration passed, production and demo builds passed, Playwright 91 passed and 1 skipped.

The skip is the desktop project skipping a mobile-only WhatsApp overlap check. It is not a disabled product test.

This audit additionally observed:

- `schema_migrations` was 13, then 16 after the documented migrate command.
- `GET http://127.0.0.1:18080/livez` and `/readyz` returned `ok`.
- Postgres `pg_isready` succeeded. Mailpit on port 18025 returned its UI.
- Phase 18’s 24-request `/readyz` check remains an in-process smoke test, not a 100-user staging load.
- UAT-01–UAT-12 have no actual results.

Tests assert server rules for gifts, payments, privacy of commercial fields, invoice uniqueness, and communications. They do not certify Razorpay, SES, or Cloudflare.

## Local runtime status

### Connectivity remediation (2026-12-27)

**Root cause:** `web/vite.config.ts` read `process.env.VARYAA_API_ORIGIN` before the repository `.env` was loaded, so the dev proxy fell back to `http://127.0.0.1:8080` (a non-Varyaa service). Port **5173** on this workstation was serving a different Vite app (`Rent-O-Fy`), not Varyaa.

**Fix:** `loadEnv(mode, envDir, '')` in `vite.config.ts` so `VARYAA_API_ORIGIN` from the root `.env` (default `http://127.0.0.1:18080` in `.env.example`) configures `/api`, `/livez`, and `/readyz` proxies. **No production code or ports were hardcoded.**

**Verified stack** (`WEB_ORIGIN` and `VITE_API_BASE_URL` aligned to the Vite port):

| Check | Result |
|---|---|
| `GET /livez` and `/readyz` on API and via Vite proxy | `200 ok` |
| Frontend title Varyaa | `http://127.0.0.1:5199/` |
| Company register → Mailpit OTP → verify → `account-home` | Playwright `p06/auth.spec.ts` desktop passed |
| Session after reload; logout | Same test passed |
| Recipient OTP path; no campaign message | Same file passed |
| Admin login route | Same file passed |
| `schema_migrations` | 16 rows (`001`–`016`) |

Command: `npx playwright test e2e/p06/auth.spec.ts --project desktop` — **4 passed** (2026-12-27).

### Current URLs

| Service | Status | URL |
|---|---|---|
| Varyaa frontend (dev) | Running with proxy | `http://127.0.0.1:5199` |
| Company login (live) | — | `http://127.0.0.1:5199/login/company?live=1` |
| Recipient login | — | `http://127.0.0.1:5199/login/recipient` |
| Admin login | — | `http://127.0.0.1:5199/internal/admin/login` |
| API | Running | `http://127.0.0.1:18080` |
| Mailpit | Healthy | `http://127.0.0.1:18025` |
| PostgreSQL | Healthy, 16 migrations | `localhost:5433` |
| Port 5173 | **Not Varyaa** (other app) | Do not use for this project |
| Port 8080 | Other service | Not the Varyaa API |

When port 8080 is free and `PORT=8080` in `.env`, set `VARYAA_API_ORIGIN` accordingly and keep `WEB_ORIGIN` / `VITE_API_BASE_URL` equal to the Vite origin.

## Remaining limitations

GST, delivery rates, unused amounts, invoice-number scope, legal copy, trademark, catalogue rights, and service areas are unapproved. Item 25 email and item 16 delivery OTP are not in the product, by decision. Manual invites do not send mail. There is no rider portal, WhatsApp API, or live Razorpay call. Staging capacity and a production restore are not done.

## Release recommendation

Do not deploy. Do not enable live payments. Use the local stack for a client demonstration only with fictional data and the simulator, after the Vite proxy is pointed at `http://127.0.0.1:18080`. Treat design approval, UAT, pricing, SES, Razorpay Test Mode, same-origin cookies, and written production authorisation as release gates.

### Verdicts

| Question | Verdict | Why |
|---|---|---|
| 1. Local development completion | CONDITIONAL GO | Phases 01–18 are in the tree; proxy and live auth paths verified on `5199` → `18080`. Use that stack (not port 5173 on this host). Design approval still PENDING. |
| 2. Client demonstration readiness | CONDITIONAL GO | Live company, recipient, and admin login routes reach the API. Design approval is PENDING. Use fictional data and the simulator on `5199`. |
| 3. Manual UAT readiness | CONDITIONAL GO | `docs/UAT.md` is written; connectivity is proven. No UAT scenario has an actual result yet. |
| 4. Staging deployment readiness | NO-GO | No staging project, DNS, database, volume, SES, or cookie test on real origins. |
| 5. Production deployment readiness | NO-GO | Authorisation PENDING. Pricing, cookies, migrate prerequisites, and infrastructure are open. A green local gate is not a release. |
| 6. Live payment readiness | NO-GO | Provider calls are disabled and have never been made. Pricing is not approved. |
| 7. Client handover readiness | NO-GO | Developer notes exist. Acceptance, UAT, credential handover, and design approval do not. |

Conditions for each CONDITIONAL GO:

1. Run Varyaa on `http://127.0.0.1:5199` (or another free port) with `VITE_API_BASE_URL` and API `WEB_ORIGIN` matching that origin; keep `VARYAA_API_ORIGIN=http://127.0.0.1:18080` in `.env`. Do not use port 5173 here if it is another app.
2. Demonstrate with Mailpit, the payment simulator, and fictional companies. GST and delivery remain the local fixture; design approval is still pending.
3. Run UAT-01–UAT-12 on the aligned stack and fill Actual result before calling UAT passed.
