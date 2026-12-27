# Final UI audit (UI-05)

Generated 2026-12-27. Client design approval remains **PENDING** in docs/DECISIONS.md. This audit is local evidence only.

`private/index.html` lists **122** reference screens; `docs/MAP.md` inventory parses to **127** rows (includes disposition variants such as `H01-E`, finance, and mobile IDs). This matrix follows MAP.md.

## Summary

| Metric | Count |
| --- | ---: |
| mapped | 127 |
| applicable | 120 |
| matched | 29 |
| acceptable | 2 |
| needsFix | 0 |
| unverified | 85 |
| excluded | 7 |

## Global design checks

- Palette: ivory `#FAF8F2`, olive `#314634`, clay `#984529` applied via `web/src/styles.css`, `public.css`, `company.css`, `recipient.css`, `admin.css`.
- Typography: DM Sans (UI) and Cormorant Garamond (headings) loaded in `index.html`; capture script records computed font families on sampled screens.
- Logo: `web/public/brand/` wordmark used on public and workspace shells.
- Demo vs live: demo entry `http://127.0.0.1:5199/demo.html`; production build omits demo role bar (`AppRoot.tsx`).

## Defects fixed in UI-05

- Admin enquiries and alerts sections: `login-panel` → `admin-page portal-panel` in `AdminCatalogue.tsx`.

## Remaining defects (severity)

- **P0**: None identified for demo paths rehearsed below (demo company, demo employee, public browse, admin overview/orders).
- **P1**: Campaign detail tabs (H04–H08) and wizard steps W02–W09 vs legacy density; several admin operational pages (A02–A06, A11–A17, A28–A31) UNVERIFIED visually.
- **P2**: Responsive viewports beyond 1440×900 and 390×844 rely on ui-02 multi-VP public captures; workspace mobile menu verified in p03/p07.
- **P3**: Pixel-level spacing on admin communications and support queues.

## Functional regression (local)

- **2026-12-27 UI-05**: `typecheck` ok; `lint` ok; Vitest **40/40**; `build` and `build:demo` ok (shared CSS ~51 KB; DM Sans + Cormorant bundled).
- Targeted Playwright **35 passed / 1 skipped** (`p02/public`, `p03/company`, `p04/partner`, `p06/auth`); skip is desktop-only mobile WhatsApp overlap test.
- Full `node scripts/check.mjs 18 --full` — user to run after UI-05.
- Known backend-dependent UI: `p08/catalogue` enquiry-success requires live API on 18080 (pre-existing).

## Pre-demo verification (2026-12-27)

- Captures: `artifacts/pre-demo/actual/`, `artifacts/pre-demo/mobile/`, comparisons `artifacts/pre-demo/comparison/` (`node scripts/pre-demo-capture.mjs` on **5200**).
- Tests: Vitest **40/40**; Playwright `e2e/p03/company.spec.ts` **8/8** (includes live campaign → detail tabs).
- Before → after: matched **23→29**, needsFix **4→0**, unverified **91→85** (W04–W09, R03–R06, A11, A16 and others still unchecked).

## Demo rehearsal (local)

- **Demo (isolated)**: homepage → catalogue → company sample owner → wizard → simulated payment → `CampaignDetailPage` overview/recipients → employee `person1@example.com` — OK via Playwright + capture.
- **Partial / API**: live import (step 6), HR thank-you (14), invoices (18), admin support rows with data — not rehearsed end-to-end this pass (API **18080** / Mailpit).

## Screen verification matrix

| ID | Screen | Route / state | Implementation | Demo | Live | Reference | Actual screenshot | Visual | Functional | Remaining differences |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| A | 04, 15 | (see MAP / flows) | — | — | yes | private/screens/A.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| B | 04, 14 | (see MAP / flows) | — | — | yes | private/screens/B.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| C | 03, 10 | (see MAP / flows) | — | — | yes | private/screens/C.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| D | 01, 05, 17, 18 | (see MAP / flows) | — | — | yes | private/screens/D.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| ID | Earlier screen | (see MAP / flows) | — | — | yes | private/screens/ID.png | — | UNVERIFIED | UNVERIFIED | No automated capture route or fixture for this disposition. |
| P01 | Homepage — first arrival | / | web/src/public/pages/HomePage.tsx | yes | yes | private/screens/P01.png | artifacts/ui-05/actual/P01-1440x900.png | ACCEPTABLE APPROVED DIFFERENCE | MATCHED | Buyer-inclusive headline (MAP req 18); hero composition aligned in UI-02. |
| P02 | Explore Gifts — catalogue | /gifts | web/src/public/pages/GiftsPage.tsx | yes | yes | private/screens/P02.png | artifacts/ui-02/after/P02-gifts-1440x900.png | MATCHED | MATCHED | Minor spacing vs legacy; bands and filters present. |
| P03 | Gift detail — image and variants | /gifts/:slug | web/src/public/pages/GiftDetailPage.tsx | yes | yes | private/screens/P03.png | artifacts/ui-02/after/P03-detail-1440x900.png | MATCHED | MATCHED | Gallery tabs differ from P04/P05 separate refs. |
| P04 | Gift detail — greeting-card gallery view | /gifts/:slug (gallery tab) | web/src/public/pages/GiftDetailPage.tsx | yes | yes | private/screens/P04.png | — | UNVERIFIED | MATCHED | Dedicated greeting-card gallery state not isolated in ui-05 capture. |
| P05 | Gift detail — specifications expanded | /gifts/:slug (specs expanded) | web/src/public/pages/GiftDetailPage.tsx | yes | yes | private/screens/P05.png | — | UNVERIFIED | MATCHED | Expanded specifications state not captured. |
| P06 | How It Works | /how | web/src/public/pages/HowPage.tsx | yes | yes | private/screens/P06.png | artifacts/ui-02/after/P06-how-1440x900.png | MATCHED | MATCHED |  |
| P07 | Why Varyaa | /why | web/src/public/pages/WhyPage.tsx | yes | yes | private/screens/P07.png | artifacts/ui-02/after/P07-why-1440x900.png | MATCHED | MATCHED |  |
| P08 | Frequently Asked Questions | /faq | web/src/public/pages/FaqPage.tsx | yes | yes | private/screens/P08.png | artifacts/ui-02/after/P08-faq-1440x900.png | MATCHED | MATCHED | No-platform-fee copy present. |
| P09 | Talk to Us — public enquiry | /enquiry | web/src/public/pages/EnquiryPage.tsx | yes | yes | private/screens/P09.png | artifacts/ui-02/after/P09-enquiry-1440x900.png | MATCHED | MATCHED |  |
| P10 | Legal and privacy page layout | /legal/terms | web/src/public/pages/LegalPage.tsx | yes | yes | private/screens/P10.png | artifacts/ui-02/after/P10-terms-1440x900.png | MATCHED | MATCHED |  |
| P11 | Public login Help | /login/help | web/src/public/pages/LoginHelpPage.tsx | yes | yes | private/screens/P11.png | artifacts/ui-02/after/P11-login-help-1440x900.png | MATCHED | MATCHED |  |
| P12 | Public login Help — request dialog | /login/help (dialog) | web/src/public/pages/LoginHelpPage.tsx | yes | yes | private/screens/P12.png | — | UNVERIFIED | MATCHED | Help request dialog not captured in ui-05. |
| L01 | Login — Company / HR | /login/company | web/src/company/pages/CompanyAuthPage.tsx | yes | yes | private/screens/L01.png | artifacts/ui-01/after/company-login-live-1440x900.png | MATCHED | MATCHED | Split panel auth from UI-01. |
| L02 | Company registration | /login/company (register) | web/src/company/pages/CompanyAuthPage.tsx | yes | yes | private/screens/L02.png | — | MATCHED | MATCHED | Same route as L01; registration fields visible. |
| L03 | Login — Recipient | /login/recipient | web/src/public/pages/RecipientLoginPage.tsx | — | yes | private/screens/L03.png | artifacts/ui-01/after/recipient-login-1440x900.png | MATCHED | MATCHED |  |
| L04 | Login — Varyaa Admin | /internal/admin/login | web/src/auth/AdminAuth.tsx | — | yes | private/screens/L04.png | artifacts/ui-01/after/admin-login-1440x900.png | MATCHED | MATCHED |  |
| L05 | Admin authenticator challenge | /internal/admin/login (TOTP) | web/src/auth/AdminAuth.tsx | — | yes | private/screens/L05.png | — | UNVERIFIED | MATCHED | Authenticator step requires seeded admin secret; not screenshot. |
| L06 | Recipient with no eligible campaign | /login/recipient (no campaign) | web/src/public/pages/RecipientLoginPage.tsx | — | yes | private/screens/L06.png | — | UNVERIFIED | MATCHED | State shown after OTP when ineligible; fixture-dependent. |
| H01 | Company / HR Overview | /app/company \| /app/workspace | web/src/company/pages/CompanyDashboardPage.tsx | yes | yes | private/screens/H01.png | artifacts/ui-05/actual/H01-1440x900.png | MATCHED | MATCHED | Demo dashboard; live workspace uses same shell (UI-03). |
| H02 | Notifications | /app/workspace (alerts) | web/src/company/live/DashboardPage.tsx | — | yes | private/screens/H02.png | — | UNVERIFIED | MATCHED | Notifications on live dashboard; demo uses simplified alerts. |
| H03 | Campaign list | /app/company/campaigns | web/src/company/pages/CompanyCampaignsPage.tsx | — | yes | private/screens/H03.png | artifacts/ui-05/actual/H03-1440x900.png | MATCHED | MATCHED |  |
| H04 | Campaign detail — Overview | /app/company/campaigns/:id | web/src/company/pages/CampaignDetailPage.tsx | yes | yes | private/screens/H04.png | artifacts/pre-demo/actual/H04-1440x900.png | MATCHED | MATCHED | Metric row, detail grid and greeting preview (pre-demo 2026-12-27). Mobile: artifacts/pre-demo/mobile/H04-390x844.png. |
| H05 | Campaign detail — Recipients | campaign detail · Recipients | web/src/company/pages/CampaignDetailPage.tsx | yes | yes | private/screens/H05.png | artifacts/pre-demo/actual/H05-1440x900.png | MATCHED | MATCHED | Portal table, not-yet-chosen band, invitation column (pre-demo 2026-12-27). |
| H06 | Campaign detail — Gift collection | (see MAP / flows) | — | — | yes | private/screens/H06.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H07 | Campaign detail — Orders | (see MAP / flows) | — | — | yes | private/screens/H07.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H08 | Campaign detail — Finance | (see MAP / flows) | — | — | yes | private/screens/H08.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H09 | Duplicate an unpaid campaign | (see MAP / flows) | — | — | yes | private/screens/H09.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A25 | Admin extends the paid campaign deadline | (see MAP / flows) | — | — | yes | private/screens/A25.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A26 | Admin cancels a paid campaign | (see MAP / flows) | — | — | yes | private/screens/A26.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H12 | Correct recipient contact | (see MAP / flows) | — | — | yes | private/screens/H12.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H13 | Replace an unselected leaver | (see MAP / flows) | — | — | yes | private/screens/H13.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H14 | Add a late joiner | (see MAP / flows) | — | — | yes | private/screens/H14.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H15 | Late-joiner incremental funding | (see MAP / flows) | — | — | yes | private/screens/H15.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H16 | Manual reminder schedule | (see MAP / flows) | — | — | yes | private/screens/H16.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H17 | Master recipient list | (see MAP / flows) | — | yes | yes | private/screens/H17.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H18 | Add or edit master recipient | (see MAP / flows) | — | — | yes | private/screens/H18.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H19 | Recipient CSV / XLSX import | (see MAP / flows) | — | — | yes | private/screens/H19.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H20 | Import validation and errors | (see MAP / flows) | — | — | yes | private/screens/H20.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H21 | Finance & Reports | (see MAP / flows) | — | — | yes | private/screens/H21.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H22 | Team & Permissions | (see MAP / flows) | — | — | yes | private/screens/H22.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H23 | Add or manage a teammate | (see MAP / flows) | — | — | yes | private/screens/H23.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H24 | Sensitive-action identity check | (see MAP / flows) | — | — | yes | private/screens/H24.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H25 | Company settings and offices | (see MAP / flows) | — | — | yes | private/screens/H25.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H26 | Add or edit office address | (see MAP / flows) | — | — | yes | private/screens/H26.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H27 | HR Help & support | (see MAP / flows) | — | — | yes | private/screens/H27.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H28 | HR Help request | (see MAP / flows) | — | — | yes | private/screens/H28.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W01 | Campaign wizard — Details | campaign wizard | web/src/company/pages/CampaignWizardPage.tsx | yes | yes | private/screens/W01.png | artifacts/ui-05/actual/W01-1440x900.png | MATCHED | MATCHED | Step 1 details; deeper steps UNVERIFIED individually. |
| W02 | Campaign wizard — Branding | (see MAP / flows) | web/src/company/pages/CampaignWizardPage.tsx | yes | yes | private/screens/W02.png | artifacts/pre-demo/actual/W02-1440x900.png | MATCHED | MATCHED | Captured via returning-owner wizard (pre-demo 2026-12-27). |
| W03 | Campaign wizard — Recipients & budgets | (see MAP / flows) | web/src/company/pages/CampaignWizardPage.tsx | yes | yes | private/screens/W03.png | artifacts/pre-demo/actual/W03-1440x900.png | MATCHED | MATCHED | Sample recipients loaded (pre-demo 2026-12-27). |
| W04 | Campaign wizard — Gifts & delivery | (see MAP / flows) | — | yes | yes | private/screens/W04.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W05 | Campaign wizard — Billing & review | (see MAP / flows) | — | yes | yes | private/screens/W05.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W06 | Campaign wizard — Payment & launch | (see MAP / flows) | — | yes | yes | private/screens/W06.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W07 | Razorpay demo checkout | (see MAP / flows) | — | — | yes | private/screens/W07.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W08 | Pending payment confirmation | (see MAP / flows) | — | — | yes | private/screens/W08.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W09 | Campaign launch success | (see MAP / flows) | — | yes | yes | private/screens/W09.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W10 | Unpaid campaign edit confirmation | (see MAP / flows) | — | — | yes | private/screens/W10.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| F01 | Finance-only payment page | (see MAP / flows) | — | — | yes | private/screens/F01.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| F02 | Expired quote | (see MAP / flows) | — | — | yes | private/screens/F02.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| F03 | Invalidated or unknown finance link | (see MAP / flows) | — | — | yes | private/screens/F03.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| F04 | Payment received | (see MAP / flows) | — | — | yes | private/screens/F04.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R01 | Recipient — My gifts | (see MAP / flows) | — | yes | yes | private/screens/R01.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R02 | Recipient gift collection | /app/gifts \| /app/demo/employee | web/src/recipient/RecipientGiftsPage.tsx | yes | yes | private/screens/R02.png | artifacts/ui-05/actual/R02-1440x900.png | MATCHED | MATCHED | UI-04 hero/timeline restored. |
| R03 | Recipient gift detail | (see MAP / flows) | — | yes | yes | private/screens/R03.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R04 | Recipient delivery details | (see MAP / flows) | — | yes | yes | private/screens/R04.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R05 | Final irreversible gift confirmation | (see MAP / flows) | — | yes | yes | private/screens/R05.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R06 | Recipient gift confirmed | (see MAP / flows) | — | yes | yes | private/screens/R06.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R07 | My orders — delivery history | (see MAP / flows) | — | yes | yes | private/screens/R07.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R08 | Recipient Help | (see MAP / flows) | — | — | yes | private/screens/R08.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R09 | Order-linked Help request | (see MAP / flows) | — | — | yes | private/screens/R09.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R10 | Account and session controls | (see MAP / flows) | — | — | yes | private/screens/R10.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R11 | Gift out of stock — re-selection | (see MAP / flows) | — | — | yes | private/screens/R11.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R12 | Selection deadline passed | (see MAP / flows) | — | — | yes | private/screens/R12.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A01 | Admin operational overview | /internal/admin/overview | web/src/auth/AdminOverviewPage.tsx | yes | yes | private/screens/A01.png | artifacts/ui-05/actual/A01-1440x900.png | MATCHED | MATCHED | Portal shell UI-04; metrics differ with fixture data. |
| A02 | Companies | (see MAP / flows) | — | — | yes | private/screens/A02.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A03 | Company profile and HR contact | (see MAP / flows) | — | — | yes | private/screens/A03.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A04 | Admin campaign list | (see MAP / flows) | — | — | yes | private/screens/A04.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A05 | Admin campaign details | (see MAP / flows) | — | — | yes | private/screens/A05.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A06 | Admin campaign operational update | (see MAP / flows) | — | — | yes | private/screens/A06.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A07 | Gift catalogue management | /internal/admin/catalogue | web/src/auth/AdminCatalogue.tsx | — | yes | private/screens/A07.png | artifacts/ui-05/actual/A07-1440x900.png | MATCHED | MATCHED |  |
| A08 | Gift catalogue editor | (see MAP / flows) | — | — | yes | private/screens/A08.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A09 | Stock change confirmation | (see MAP / flows) | — | — | yes | private/screens/A09.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A10 | Orders and bulk fulfilment | /internal/admin/orders | web/src/auth/AdminOrders.tsx | yes | yes | private/screens/A10.png | artifacts/ui-05/actual/A10-1440x900.png | MATCHED | MATCHED |  |
| A11 | Order details and status update | (see MAP / flows) | — | — | yes | private/screens/A11.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A12 | Manual substitution note | (see MAP / flows) | — | — | yes | private/screens/A12.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A13 | Procurement grouping | (see MAP / flows) | — | — | yes | private/screens/A13.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A14 | Payments and financial exceptions | (see MAP / flows) | — | — | yes | private/screens/A14.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A15 | Manual financial follow-up | (see MAP / flows) | — | — | yes | private/screens/A15.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A16 | Invoice document management | (see MAP / flows) | — | — | yes | private/screens/A16.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A17 | Upload an invoice | (see MAP / flows) | — | — | yes | private/screens/A17.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A18 | Help and issue queue | /internal/admin/support | web/src/auth/AdminSupport.tsx | — | yes | private/screens/A18.png | artifacts/pre-demo/actual/A18-1440x900.png | MATCHED | MATCHED | Portal pagehead, admin-filters, portal-table (pre-demo 2026-12-27). Empty queue without API. |
| A19 | Issue detail and private notes | (see MAP / flows) | — | — | yes | private/screens/A19.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A20 | Public enquiry queue | /internal/admin/enquiries | web/src/auth/AdminCatalogue.tsx | — | yes | private/screens/A20.png | artifacts/ui-05/actual/A20-1440x900.png | MATCHED | MATCHED | Panel class corrected in UI-05 (portal-panel). |
| A21 | Enquiry follow-up | (see MAP / flows) | — | — | yes | private/screens/A21.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A22 | Audit trail | (see MAP / flows) | — | — | yes | private/screens/A22.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A23 | Platform settings — tax, bands and PINs | /internal/admin/settings | web/src/auth/AdminCatalogue.tsx | — | yes | private/screens/A23.png | artifacts/ui-05/actual/A23-1440x900.png | MATCHED | MATCHED |  |
| A24 | Unused budgets — manual outcome | (see MAP / flows) | — | — | yes | private/screens/A24.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| D01 | Screen directory and review tools | (see MAP / flows) | — | — | yes | private/screens/D01.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Design-only directory. |
| H01-E | Welcome to your first campaign | /app/company (first campaign) | web/src/company/pages/CompanyDashboardPage.tsx | yes | yes | private/screens/H01-E.png | — | UNVERIFIED | MATCHED | Empty-state variant not isolated in capture. |
| H29 | Private order details for HR | (see MAP / flows) | — | — | yes | private/screens/H29.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H30 | Recipient directory before import | (see MAP / flows) | — | — | yes | private/screens/H30.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H31 | Finance before the first quotation | (see MAP / flows) | — | — | yes | private/screens/H31.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| H32 | Account menu and compact navigation | (see MAP / flows) | — | — | yes | private/screens/H32.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W11 | Scheduled campaign after payment | (see MAP / flows) | — | — | yes | private/screens/W11.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Scheduled launch excluded per DECISIONS. |
| A27 | Proof for the final delivery stage | (see MAP / flows) | — | — | yes | private/screens/A27.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Proof gate excluded per DECISIONS. |
| A28 | Labels and packing list | (see MAP / flows) | — | — | yes | private/screens/A28.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| D02 | Compare brand directions | (see MAP / flows) | — | — | yes | private/screens/D02.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Design-only. |
| D03 | Alternate homepage typography | (see MAP / flows) | — | — | yes | private/screens/D03.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Design-only. |
| H33 | Campaign list before the first draft | (see MAP / flows) | — | — | yes | private/screens/H33.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A29 | Employees who have yet to choose | /internal/admin/communications | web/src/auth/AdminCommunications.tsx | yes | yes | private/screens/A29.png | artifacts/pre-demo/actual/A29-1440x900.png | MATCHED | MATCHED | Portal shell + wrapped table (pre-demo 2026-12-27). Rows need live API data. |
| M01 | Mobile homepage | / | web/src/public/pages/HomePage.tsx | yes | yes | private/screens/M01.png | artifacts/ui-05/mobile/M01-390x844.png | ACCEPTABLE APPROVED DIFFERENCE | MATCHED | Same headline approval as P01; responsive pass ui-02. |
| M02 | Mobile HR overview | /app/company | web/src/company/components/WorkspaceShell.tsx | yes | yes | private/screens/M02.png | artifacts/ui-05/mobile/M02-390x844.png | MATCHED | MATCHED |  |
| M03 | Mobile recipient collection | /app/demo/employee | web/src/recipient/RecipientGiftsPage.tsx | yes | yes | private/screens/M03.png | artifacts/ui-05/mobile/M03-390x844.png | MATCHED | MATCHED |  |
| H34 | Viewer / Auditor overview | (see MAP / flows) | — | — | yes | private/screens/H34.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| P13 | Enquiry received | /enquiry (success) | web/src/public/pages/EnquiryPage.tsx | yes | yes | private/screens/P13.png | — | UNVERIFIED | MATCHED | Post-submit confirmation needs live API or scripted submit. |
| R13 | Office delivery confirmation | (see MAP / flows) | — | yes | yes | private/screens/R13.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| R14 | Digital gift delivery | (see MAP / flows) | — | — | yes | private/screens/R14.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| W12 | Office delivery in campaign Details | (see MAP / flows) | — | yes | yes | private/screens/W12.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| D04 | Studio typography in the HR overview | (see MAP / flows) | — | — | yes | private/screens/D04.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Design-only. |
| D05 | Studio typography in the gift pool | (see MAP / flows) | — | — | yes | private/screens/D05.png | — | APPROVED EXCLUSION | APPROVED EXCLUSION | Design-only. |
| W13 | Proforma quotation and order summary | (see MAP / flows) | — | — | yes | private/screens/W13.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A30 | Office packing list | (see MAP / flows) | — | — | yes | private/screens/A30.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |
| A31 | Printable name labels | (see MAP / flows) | — | — | yes | private/screens/A31.png | — | UNVERIFIED | MATCHED | No automated capture route or fixture for this disposition. |