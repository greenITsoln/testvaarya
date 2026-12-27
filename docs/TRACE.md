# Requirements traceability — Phase 18A

Audit date 2026-12-27. Sources: docs/MAP.md, docs/FLOW.md, docs/DECISIONS.md, phase docs 01–17. Classifications describe local code and tests. Client design approval and production deployment authorisation stay PENDING. This is not a Phase 18 PASS.

## Area coverage

| Area | Class | Evidence |
|---|---|---|
| 1 Public site and catalogue | IMPLEMENTED AND TESTED | `web/e2e/p02/public.spec.ts`, `api/internal/integration/catalogue_test.go` |
| 2 Registration, auth, permissions | IMPLEMENTED AND TESTED | `api/internal/integration/auth_test.go`, `web/e2e/p06/auth.spec.ts` |
| 3 Profile, branding, team | IMPLEMENTED AND TESTED | `api/internal/integration/company_access_test.go`, `api/internal/integration/campaigns_test.go` |
| 4 Employee upload and recipients | IMPLEMENTED AND TESTED | `api/internal/recipient/import_test.go`, `api/internal/integration/recipients_test.go` |
| 5 Campaign and gift rules | IMPLEMENTED AND TESTED | `api/internal/campaign/gifts_test.go`, `api/internal/integration/campaigns_test.go` |
| 6 Budget, quotation, billing | PARTIAL | `api/internal/finance/money_test.go`, `api/internal/integration/finance_test.go`. Approved GST and delivery charges are not set. |
| 7 Payment simulation | IMPLEMENTED AND TESTED | `api/internal/integration/payment_test.go`. Live provider calls stay disabled. |
| 8 Employee choice and confirmation | IMPLEMENTED AND TESTED | `api/internal/integration/selection_test.go`, `web/e2e/p14/selection.spec.ts` |
| 9 Inventory and stock | IMPLEMENTED AND TESTED | `api/internal/integration/selection_test.go` |
| 10 Delivery, orders, procurement, labels | IMPLEMENTED AND TESTED | `api/internal/integration/orders_admin_test.go`, `api/internal/integration/orders_export_test.go` |
| 11 Manual invitations and reminders | IMPLEMENTED AND TESTED | `api/internal/integration/communications_test.go` |
| 12 Invoices, finance, reporting, exports | PARTIAL | `api/internal/integration/invoice_test.go`, `api/internal/integration/reporting_test.go`. Tax basis and invoice-number scope await Finance. |
| 13 Help, support, dashboard alerts | IMPLEMENTED AND TESTED | `api/internal/integration/support_test.go`, `api/internal/integration/alerts_test.go` |
| 14 Admin operations | IMPLEMENTED AND TESTED | Integration tests above. Several admin Playwright specs only load the shell. |
| 15 Privacy and role isolation | IMPLEMENTED AND TESTED | `api/internal/integration/recipient_privacy_test.go`, `api/internal/integration/selection_test.go` |
| 16 Mobile and desktop | PARTIAL | Playwright mobile and desktop projects. Most journeys are not repeated on both. |
| 17 Production configuration | IMPLEMENTED AND TESTED | `api/internal/config/config_test.go`, `api/internal/deploy/package_test.go`, `docs/deployment.md`. Deploy itself is not authorised. |

## Changes 01–27 and A–D

| ID | Class | Evidence |
|---|---|---|
| 01 Alerts | IMPLEMENTED AND TESTED | `api/internal/integration/alerts_test.go`, `catalogue_test.go`, `finance_test.go`, `payment_test.go`, `support_test.go`, `web/src/auth/AdminCatalogue.tsx` |
| 02 Order filters | IMPLEMENTED AND TESTED | `orders_admin_test.go` label text via `PDFPlainText`. `web/e2e/p18/orders.spec.ts` filters company and campaign, resets, and checks CSV plus label text on desktop and mobile. |
| 03 Empty attention | IMPLEMENTED AND TESTED | `reporting_test.go`, `api/internal/reporting/dashboard.go` |
| 04 Invoice reference | PARTIAL | Required number, trim and duplicate reject: `invoice_test.go`. `docs/phases/16.md` and `docs/MAP.md` item 04 tell Finance to confirm the numbering boundary and allow multiple invoices per campaign. Until that confirmation, `docs/finance.md` and `tax_invoices_normalized_unique` keep uniqueness platform-wide. |
| 05 Two gifts per band | IMPLEMENTED AND TESTED | `api/internal/campaign/gifts_test.go` |
| 06 Single deadline | IMPLEMENTED AND TESTED | `api/internal/campaign/deadline_test.go`. Scheduled launch stays excluded. |
| 07 Audience | IMPLEMENTED AND TESTED | `api/internal/integration/campaigns_test.go` |
| 08 Returning branding | IMPLEMENTED AND TESTED | `campaigns_test.go` |
| 09 Delivery cards | IMPLEMENTED AND TESTED | `api/internal/integration/campaigns_test.go`, `api/internal/integration/selection_test.go` |
| 10 One template row | IMPLEMENTED AND TESTED | `api/internal/recipient/import_test.go` |
| 11 Optional employee ID | IMPLEMENTED AND TESTED | `api/internal/recipient/import_test.go` |
| 12 Greeting visual | IMPLEMENTED AND TESTED | `api/internal/selection/copy_test.go`, `web/e2e/p14/selection.spec.ts` |
| 13 Quiet footer | IMPLEMENTED AND TESTED | `web/e2e/p18/branding.spec.ts` on a normal collection, desktop and mobile. Replacement copy renders only when reselection is required (`RecipientGiftsPage.tsx`). |
| 14 Progress | IMPLEMENTED AND TESTED | `web/e2e/p14/selection.spec.ts` |
| 15 PIN and areas | IMPLEMENTED AND TESTED | `selection_test.go`, `catalogue_test.go` |
| 16 Delivery code | OUT OF SCOPE | `docs/scope/S29.md` and `docs/scope/S15.md` exclude delivery OTP, codes and rider verification. `docs/DECISIONS.md` holds item 16. Standard tracking only. |
| 17 Hero overlap | IMPLEMENTED AND TESTED | `web/e2e/p02/public.spec.ts`. Desktop skips this mobile-only check. |
| 18 Buyer headline | IMPLEMENTED AND TESTED | `docs/UI.md` headline and subline, asserted in `web/e2e/p18/branding.spec.ts`. `docs/scope/copy8.md` still proposes a different headline; client design approval is pending, so that sentence was not swapped in. |
| 19 Tagline | IMPLEMENTED AND TESTED | `public.spec.ts` |
| 20 Pricing line | PARTIAL | No-platform-fee line is tested. Approved GST and delivery figures are not published. |
| 21 Logo | PARTIAL | `web/src/public/components/VaryaaLogo.tsx`. Trademark review and print checks are not done. |
| 22 Palette | IMPLEMENTED AND TESTED | Ivory `#FAF8F2`, olive `#314634` and clay `#984529` kept. Measured pairs: olive/ivory 9.62:1, clay/ivory 6.14:1, white/clay 6.53:1. WhatsApp label was 1.98:1 on `#25D366` and is now `#0E6B3A` (6.60:1). Disabled sidebar text was 4.17:1 and is now `#C5CBB8` (6.13:1). Faded unavailable cards no longer drop status text below 4.5:1. `web/e2e/p18/branding.spec.ts` checks body, primary action and WhatsApp. |
| 23 Typography | IMPLEMENTED AND TESTED | DM Sans 400/500/600/700 and Cormorant Garamond 400/700 are local WOFF2 files under `web/src/fonts/`, SIL OFL 1.1. `branding.spec.ts` checks `document.fonts` and that the measured faces are not Georgia or generic sans. |
| 24 Launch window | IMPLEMENTED AND TESTED | `communications_test.go`. Sends stay manual. |
| 25 Payment email | BLOCKED BY EXTERNAL DEPENDENCY | `docs/MAP.md` item 25 and phases 04 and 12 still require a payment confirmation email once outbound operational email is approved. `docs/DECISIONS.md` holds item 25. `docs/scope/S29.md` excludes automated campaign email except login OTP. Dashboard alerts do not replace that email. In-app copy only: `communications_copy_test.go`. |
| 26 Reminder language | IMPLEMENTED AND TESTED | `dashboard.go`, `communications_test.go` |
| 27 Invitation status | IMPLEMENTED AND TESTED | `communications_test.go`, `web/src/company/live/ParticipationPanel.tsx` |
| A Manual invite/reminder | IMPLEMENTED AND TESTED | `docs/scope/S17.md` manual reminders, `docs/DECISIONS.md` manual Admin invites, phases 04 and 15 item A. `communications_test.go`. Only Mark as sent writes status. No automatic send. |
| B Thank-you | IMPLEMENTED AND TESTED | `selection_test.go`, `web/e2e/p14/selection.spec.ts` |
| C Logo placement | IMPLEMENTED AND TESTED | `campaigns_test.go` |
| D Stack and restore docs | PARTIAL | `docs/schema.md`, `docs/deployment.md`. 18B-2 rechecked a disposable restore: `varyaa_test` dump restored into `varyaa_restore_drill_*` with 16 `schema_migrations` rows, then dropped. File drill checksum matched after directory replacement. Developer database and file root were not overwritten. Phase 18 release reconciliation is still open. |

Counts after 18C: 25 IMPLEMENTED AND TESTED, 0 IMPLEMENTED BUT UNVERIFIED, 4 PARTIAL, 1 OUT OF SCOPE, 0 MISSING, 1 BLOCKED BY EXTERNAL DEPENDENCY. Outstanding development defects: none recorded. Manual UAT is pending and is not counted as tested.

## Release reconciliation (18C)

| Row | Release class | Why it is not closed |
|---|---|---|
| 04 Invoice reference | Pending business confirmation | Upload, trim, and platform-wide duplicate rejection are tested. Finance has not confirmed another numbering boundary. |
| 20 Pricing line | Pending business confirmation | The no-platform-fee sentence is tested. GST and delivery figures are not approved. |
| 21 Logo | Pending business confirmation | The mark renders. Trademark review and print checks are not done. |
| 25 Payment email | Pending business confirmation | Held in `docs/DECISIONS.md`. In-app copy exists. Alerts do not replace the email. |
| 16 Delivery code | Approved exclusion | `docs/scope/S29.md` excludes delivery OTP and rider verification. |
| D Stack and restore | Pending production verification | Local schema, deployment, handover, and disposable restore drills exist. Production retention, staging load, and a production restore are not done. |

Infrastructure still open: Railway, Cloudflare, DNS, managed Postgres, persistent files, SES, and Razorpay live mode. See `docs/PRODUCTION_READINESS.md`.

## Lint and skipped test

`npx oxlint src e2e` in `web/` on 2026-12-27 after 18B-1: 0 warnings, 0 errors. Hook loads were moved off synchronous effect setState, and `useCompany` / `messageOf` moved to `web/src/company/live/session.ts`. No rule was disabled.

`web/e2e/p02/public.spec.ts` skips the WhatsApp overlap check when `isMobile` is false. The mobile project still runs it. Not a product skip.

## Phase 18B-2 evidence

`go test -tags=integration -count=1 -run TestPhase18 ./internal/integration/` with `APP_ENV=test`: `TestPhase18CrossRoleJourney` passed; `TestPhase18BoundedLoad` passed (24 `/readyz` calls, 8 workers, 0 errors, p50 1.0 ms, p95 19.2 ms, in-process only). `npx playwright test e2e/p18/a11y.spec.ts`: 2 passed (desktop and mobile). `node scripts/ops/file-restore-verify.mjs` passed. Database restore drill passed and dropped the disposable database. No new product defect was found, so no screen was redesigned. Staging load of 100 users was not run. Full `node scripts/check.mjs 18` was not run.

## Phase 18B-1 evidence

`go test -count=1 -run TestLabelPDFTextIncludesNameAndEmptyFilter ./internal/selection/` passed. `go test -tags=integration -count=1 -run TestAdminOrdersListBulkAndFailedDelivery ./internal/integration/` passed with `APP_ENV=test`. `npm test` in `web/`: 37/37. `npx playwright test e2e/p18` with `VARYAA_E2E_API=1`: 8 passed, 0 failed (desktop and mobile). Full `node scripts/check.mjs 18` was not run. Phase 18 stays PENDING VALIDATION.
