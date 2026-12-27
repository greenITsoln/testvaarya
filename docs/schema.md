# Database schema

One PostgreSQL database. Stored timestamps are `timestamptz` in UTC. Business-facing presentation uses `Asia/Kolkata`. Money columns are `bigint` paise. Sections below match migrations `001` through the invoice, order, and support migrations. The diagram is the foundation; later sections name the added tables.

Company and user facts live on `companies` and `users`. Other tables reference those ids. Platform admin is `users.platform_role`, not a company membership role.

```mermaid
erDiagram
  users ||--o{ memberships : joins
  companies ||--o{ memberships : scopes
  users ||--o{ sessions : authenticates
  users ||--o{ consents : accepts
  companies ||--o{ consents : scopes
  users ||--o{ audit_log : acts
  companies ||--o{ audit_log : scopes
  companies ||--o{ file_metadata : owns
  users ||--o{ file_metadata : creates
  companies ||--o{ outbox : emits
  users {
    uuid id PK
    text email
    text platform_role
  }
  companies {
    uuid id PK
    text legal_name
    text presentation_timezone
  }
  memberships {
    uuid id PK
    uuid company_id FK
    uuid user_id FK
    text role
  }
  sessions {
    uuid id PK
    uuid user_id FK
    text token_hash
  }
  consents {
    uuid id PK
    uuid user_id FK
    uuid company_id FK
  }
  audit_log {
    uuid id PK
    uuid actor_user_id FK
    uuid company_id FK
    text request_id
  }
  file_metadata {
    uuid id PK
    uuid company_id FK
    text storage_key
  }
  outbox {
    uuid id PK
    uuid company_id FK
    text event_type
  }
```

## Field dictionary

| Table | Column | Notes |
| --- | --- | --- |
| schema_migrations | version, name, checksum, applied_at | Append-only migration history. Checksum is SHA-256 of the SQL file. |
| users | id | UUID primary key. |
| users | email, email_normalized | Unique on the trimmed lower-case email. |
| users | display_name | Required. |
| users | platform_role | `none` or `platform_admin`. |
| users | created_at, updated_at | UTC. `updated_at` is trigger-maintained. |
| companies | id | UUID primary key. |
| companies | legal_name, display_name | Required master names. Display defaults to the legal name in the directory service. |
| companies | status | `active` or `suspended`. |
| companies | presentation_timezone | Defaults to `Asia/Kolkata`. |
| companies | created_at, updated_at | UTC. |
| memberships | company_id, user_id | Foreign keys. Unique together. |
| memberships | role | `owner`, `hr_manager`, `viewer`, `finance_payer`, or `recipient`. |
| memberships | status | `active` or `revoked`. |
| sessions | user_id | Foreign key. No company authority is stored here in this phase. |
| sessions | token_hash | SHA-256 hex only. Raw tokens are rejected. |
| sessions | expires_at, revoked_at, created_at | Expiry must be after creation. |
| consents | user_id, company_id | Company is optional. Unique per user, company, type, and document version, with null companies treated as equal. |
| consents | consent_type, document_version, accepted_at | Required type and version. |
| audit_log | actor_user_id, company_id | Optional foreign keys. |
| audit_log | action, entity_type, entity_id, request_id, occurred_at | Required event identity. |
| audit_log | metadata | JSON object. Password, OTP, token, address, and similar keys are removed before insert. Updates and deletes are rejected by trigger. |
| file_metadata | company_id | Required tenant foreign key. Reads must include this id. |
| file_metadata | storage_key | Unique opaque key. |
| file_metadata | content_type, byte_size, sha256 | Size is non-negative. Digest is SHA-256 hex. |
| file_metadata | created_by, created_at, expires_at | Creator is optional. |
| outbox | company_id, event_type, payload, created_at, published_at | Payload and identity are immutable. `published_at` may be set once delivery exists. Deletes are rejected. |
| recipients | company_id, email_normalized | Unique together. Email is stored in lower case for comparison. |
| recipients | employee_id | Optional text. Unique per company when present, using the lower-case value. |
| recipients | internal_ref | Stable company-scoped reference, including when employee ID is absent. |
| recipients | budget_group, department | Budget group is required. Department is informational and is not the allocation key. |
| recipients | band_id | Optional reference to an active `budget_bands` row. |
| recipients | address_line_1, address_line_2, city, state, pin | Optional HR-supplied address. Blank unless HR provided one. |
| recipients | linked_user_id | Optional future link to `users`. Import does not create a user. |
| recipients | active, created_at, updated_at | Deactivate does not delete the row. |
| recipient_import_batches | company_id, created_by, status, expires_at, result | Preview, confirmed, cancelled or expired. Result is the confirmation summary. |
| recipient_import_rows | batch_id, company_id, source_row, payload | Composite company foreign key. Payload holds the validated row, not the raw file. |

Foreign keys use `RESTRICT` on delete so audit and company history cannot be dropped through a parent delete.

## Identity additions (Phase 06)

`002_identity.sql` adds authentication state without replacing the foundation tables.

| Table | Purpose |
| --- | --- |
| otp_challenges | Purpose-bound HMAC-SHA256 of a six-digit code, expiry, attempt count, consumption, and supersession. The plaintext code is never stored. Registration details needed to finish sign-up live in `payload` until the code is consumed. |
| auth_attempts | Send, suppression, resend, and throttle events used for the 60-second cooldown, five sends per email and purpose per 15 minutes, and 20 sends per IP per 15 minutes. |
| admin_factors | AES-GCM ciphertext and nonce for the authenticator secret, plus the last accepted TOTP time step. |
| admin_challenges | Short-lived password or recovery challenges before authenticator verification. |
| recovery_codes | HMAC-SHA256 of one-time admin recovery codes. Plaintext codes are not stored. |
| sessions (added columns) | `audience` (`company`, `recipient`, `admin`), `csrf_hash`, `last_activity_at`, `keep_signed_in`, `selection_open`, `fresh_otp_until`, `campaign_ref`. Raw session tokens remain outside the database. |
| users (added columns) | `phone`, `designation`, and nullable `password_hash` for platform administrators only. |
| companies (added columns) | `website`, `company_size`, and `phone`. Display name still defaults to the legal name when registration omits it. |

`sessions.csrf_sealed` stores the sign-in CSRF token encrypted with the server secret. A session read returns that token. It does not mint a replacement. Company sessions slide for 14 days when Keep me signed in is set, and end after 12 hours when it is not. Admin sessions end 24 hours after sign-in. Recipient sessions end at the campaign deadline, or after 24 hours when reauthentication is only for tracking and Help. Fresh OTP verification is valid for 10 minutes and is required before sensitive changes.

Consent rows for `terms`, `privacy`, and `data_processing` use document version `2026-12-26`.

## Company access (Phase 07)

`003_company_access.sql` adds pending memberships, `companies.hr_user_id`, greeting, logo revision, billing columns, and `company_offices`. At most three active offices are enforced in the company transaction. HR contact fields stay on the referenced user. Logo files use `file_metadata` and a private store. Deactivated offices and audit rows are kept. A company rename updates the current company row and records the previous legal name on the new audit event. It does not rewrite older audit rows.

## Recipients (Phase 09)

`005_recipients.sql` adds the company recipient directory and temporary import batches. A recipient is one master row per company. The same email may exist in another company. Supplied employee IDs are unique per company when present, compared without case differences, and are stored as text so leading zeros remain. When employee ID is blank, `internal_ref` is still generated. `linked_user_id` is reserved for a future verified identity and is not filled by import.

HR-supplied address columns live on `recipients`. Employee-confirmed private delivery addresses are not stored in this table and are not returned by recipient APIs or exports.

Import preview writes `recipient_import_batches` and `recipient_import_rows`. Confirmation is a separate transaction. Uploading a file does not insert master rows. Abandoned row payloads are deleted 24 hours after the batch was created. Previews expire after 24 hours.

Processing limits, not directory caps: 2 MB upload, 20 MB decompressed workbook, 64 internal workbook files, and 5,000 data rows per file.

## Catalogue (Phase 08)

`004_catalogue.sql` adds budget bands, categories, occasions, suppliers, products, variants, product images, serviceable PINs, platform settings, enquiries, and dashboard alerts. Money is integer paise. GST stays null until an approved rate is stored. Public product images are separate from company file metadata.

## Campaign drafts (Phase 10)

`006_campaigns.sql` adds draft campaigns without quotation or payment tables. A campaign stays `draft` until a later phase submits it. `awaiting_payment`, `live` and `closed` are reserved and cannot be edited by this API.

`campaign_reference_counters` stores the last number issued for each Asia/Kolkata year. The first save allocates `VRY-YYYY-NNN`. The next number is not derived by counting campaign rows. The public reference is unique.

`campaigns` stores the company, occasion, audience, delivery mode, office, deadline policy, branding file, greeting, unclaimed preference, wizard step, budget mode and record version. Office and logo foreign keys include `company_id`, so another company's office or file cannot be attached. Monetary totals are not stored. Amounts stay on `budget_bands` as integer paise.

`campaign_participants` is one active company recipient per campaign. `override_band_id` is the only campaign-specific band. It does not change `recipients.band_id`. `exclude_imported_defaults` tells resolution to skip that imported band.

`campaign_group_budgets` maps a recipient budget group to a band. Department is not a key.

`campaign_gift_exclusions` lists products HR removed from the exact assigned band. Resolution still requires two distinct active in-stock products per assigned band before the draft is ready. Variants are rows on `product_variants` and do not count as extra gifts.

`logo_placement_approvals` records who approved which logo file, revision and template version (`packaging-v1`), and whether that approval can be reused for the company logo. Replacing the file supersedes the old row.

Deadline instants are calculated in UTC from Asia/Kolkata calendar dates. The default selection day is seven calendar days after a confirmed payment instant and is not saved on the draft. Before payment the API marks the projection as an estimate. An explicit HR date replaces that default. Arrival is five to eight calendar days after the selection day. The selection day is inclusive and ends at the next local midnight.

## Quotations (Phase 11)

`007_quotations.sql` adds quotations, quotation lines, frozen entitlements, the submitted gift pool, campaign billing, finance capabilities, submission idempotency and a payment-operation boundary. It does not add a payment-provider client. `campaigns_id_company_key` already exists from Phase 10 and is reused.

A quotation reference is `QTE-YYYY-NNN`, taken from `quotation_reference_counters` for the Asia/Kolkata year. It is not a count of rows and it is not a tax-invoice number. Each campaign can have many versions. At most one row per campaign has lifecycle `issued`.

Money is integer paise in INR. Gift subtotal is the sum of resolved recipient budgets. Delivery and GST come from `platform_settings.commercial_pricing`. The migration stores that key as `unconfigured`. A local seed may replace it with profile `local_fixture`. Production must not use that fixture. Issued rows copy billing, supplier, rates and totals into JSON and line tables. A trigger rejects later changes to those values. Lifecycle status, cancellation reason and `lifecycle_changed_at` can still change.

`quotation_entitlements` stores recipient id, band and paise. It does not copy name, email, phone or address. `quotation_products` stores the eligible gift id, name and campaign price. It does not copy procurement cost or vendor fields.

`finance_capabilities` stores a SHA-256 of the payment token and an encrypted copy so an authorised company user can download the same link again. The raw token is not written to logs or audit metadata. Access is payment-only, bound to one quotation, and ends when the quote expires, is cancelled, or the link is regenerated.

`payment_operations` records a provider attempt. `008_payments.sql` adds the provider order, paise amount, purpose (`initial` or `incremental`) and checkout acknowledgement. Statuses `reserving`, `pending`, `uncertain`, `review` and `captured` block an unpaid edit. Amounts are integer paise and currency is INR.

## Payments (Phase 12)

`provider_events` stores an authenticated event id and a SHA-256 of the raw body. The raw body is not stored. `payment_captures` stores one provider payment. At most one row per quotation has `effective` true. `ledger_entries` stores one credit per capture. `campaign_activations` stores one initial activation. `funded_participations` copies entitlement paise for a later selection phase and does not store a gift choice. `payment_exceptions` keeps captured funds that cannot be applied. `refund_references` and `dispute_references` are separate from a successful capture. A repeated event, payment id or activation does not create a second credit.

Quotations expire 15 days after the server issue time, stored in UTC and shown in Asia/Kolkata. Expiry is enforced when the quote or finance link is read. It does not depend on a browser countdown.

## Participation changes (Phase 13)

`010_participation.sql` adds campaign contact snapshots, contact corrections, same-budget swaps, late-joiner funding batches, deadline history, cancellation, unused-principal snapshots, manual settlements and one gift-commitment lock. It does not seed a delivery charge, GST rate, refund amount or voucher price.

`campaign_contacts` is the contact used for a paid campaign. Editing the recipient master does not change it. A corrected email stays unverified until that mailbox completes recipient login. The previous recipient session for that campaign reference is revoked. Sessions for a different campaign reference are left in place.

`funded_participations.state` is `funded`, `selected`, `expired`, `superseded` or `settled`. A swap marks the original row superseded and inserts one new funded row for the same paise and quotation. The original participant row stays with lifecycle `replaced`.

Late joiners are `pending_funding` until their own incremental quotation is captured. That quotation has `purpose = incremental` and `parent_quotation_id` pointing at the settled initial quotation. Its expiry is the earlier of 15 days and the current selection deadline. Capture funds only those entitlements. It does not change `paid_at`, `activated_at` or `selection_deadline`.

`unused_calculations` stores the funded unclaimed principal at one cutoff. Repeating closure for the same cutoff does not insert another row or another dashboard alert. The principal is not a refund. Tax and delivery adjustments stay unset. `manual_settlements` records one Admin outcome, and only when a `local_fixture` or `approved` pricing profile is configured. No provider refund or voucher purchase is made.

Close one campaign with `POST /api/v1/admin/campaigns/{campaignId}/close`. Close every due campaign with `go run ./cmd/varyaa close-deadlines` or `POST /api/v1/admin/deadlines/close`. Both are idempotent.

## Employee selection (Phase 14)

`011_selection.sql` adds gift snapshots, one order per funded entitlement, order status history, private home addresses, office snapshots, stock exceptions, replacement history and thank-you acknowledgements. It does not copy prices into recipient responses and does not change funded paise.

`gift_selections` stores the product name, variant, bundle and delivery mode at confirmation. A replacement marks that row historical and inserts a new version. `gift_orders.reference` is `ORD-YYYY-NNN` from `order_reference_counters`. The order starts as `selected`. `committed_at` is set the first time status becomes `order_confirmed` or later and is never cleared.

`private_deliveries` is the recipient-confirmed home address. Company APIs and the recipient export do not read it. `office_delivery_snapshots` copies the office at confirmation.

`stock_exceptions.phase` is `pre_commitment` or `post_commitment`. One open exception is allowed per selection. Pre-commitment sets `needs_reselection`. Post-commitment stays escalated for manual handling. `thank_you_acknowledgements` allows one row per campaign participant.

`gift_commitments` remains the entitlement lock from Phase 13. Operational commitment is `gift_orders.committed_at`, not that earlier timestamp.

Phase 15 can call `POST /api/v1/admin/orders/{orderId}/status` for the five statuses. This phase does not add bulk updates, delivery OTP, or external messages.

## Local setup

From the repository root:

```powershell
docker compose up -d --wait
```

The development data directory is the Docker volume `varyaa_pgdata`. Compose publishes PostgreSQL on host port 5433 because 5432 may already be in use. `docker/postgres/init.sql` creates `varyaa_test` on the first initialization of that volume. Do not run `docker compose down -v`.

Apply and inspect migrations:

```powershell
cd api
go run ./cmd/varyaa migrate
go run ./cmd/varyaa migrate status
```

The API refuses to serve until the compiled migrations are recorded. Repeating `migrate` does not apply the same file twice. A failed file rolls back its transaction and is not recorded.

## Rollback

Do not use an automatic down migration.

1. Take a backup before applying a migration to a database you need to keep (`node scripts/ops/db-backup.mjs` for local Docker; production tooling per [deployment.md](deployment.md)).
2. If a migration fails, its transaction is rolled back. Fix the SQL or the database state, then run `migrate` again. Confirm `migrate status` before starting the API.
3. If a migration committed and must be undone, restore the backup into a separate database and verify the rows. Write a forward migration for a compatible correction. Do not delete the development volume or drop the development database as part of normal work.
