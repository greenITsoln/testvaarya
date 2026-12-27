# Quotations and finance access

Phase 11 issues a versioned quotation when an authorised owner or HR manager submits a ready draft. The campaign becomes `awaiting_payment`. Phase 12 captures payment and sets the campaign live. See [payments.md](payments.md).

## What is still a client decision

Delivery charge rules, GST rates, the tax base, mixed product rates, shipping tax, invoice numbering and unused-amount tax treatment are not approved. See `docs/PRODUCTION_READINESS.md`. The local interim invoice rule remains platform-wide uniqueness. The database default for `commercial_pricing` is `unconfigured`. Draft review still opens. Submit and a payable draft PDF return `pricing_configuration_required` or `mixed_product_gst_unresolved`. Those responses do not turn a missing charge into zero.

`go run ./cmd/varyaa seed` installs profile `local_fixture` outside production. That fixture is fictional: flat delivery of INR 1,000 for either delivery mode, delivery included in the taxable amount, and an illustrative 18% rate used only so tests can check arithmetic. It is not a production rule. Production refuses to store or apply `local_fixture`. An approved profile can be saved later by a Varyaa Admin at `PUT /api/v1/admin/pricing`. Company users cannot edit it.

## Calculation

The API is the only pricing authority. Amounts are integer paise in INR. Gift subtotal is the sum of budgets resolved by the Phase 10 rules. The server ignores gift prices, tax rates, delivery amounts and totals sent by the browser.

Rounding for a configured rate is half up on the paise remainder: `(amount * rateBps + 5000) / 10000`. Negative amounts and overflow are rejected. A zero delivery charge is used only when the configuration sets the amount to 0 and the matching explicit-zero flag.

At quotation time the recipient has not chosen a gift. The server does not pick the highest, lowest or average product GST rate. Policy `product_rates` blocks submission with `mixed_product_gst_unresolved`. Policy `uniform` uses the configured rate for the whole taxable amount.

The preview returns `revision`. Submit must send that same value with `confirm: true` and an `Idempotency-Key`. If recipients, stock, prices, tax or delivery changed, the response is `calculation_conflict` and the preview has to be reviewed again. The same key and the same input return the original quotation. The same key with different input returns `idempotency_conflict`.

## Snapshot and validity

An issued quotation copies the campaign reference, billing, supplier, band totals, entitlement paise, eligible gift ids and prices, tax basis, delivery, totals, pricing profile and version. Later changes to the company name, billing defaults, catalogue price, product availability, recipient master data, tax settings or delivery settings do not change that row. The company campaign can still show current stock beside the frozen price.

The reference looks like `QTE-2031-001`. The version is separate. The reference is not a tax-invoice number. The PDF says "Quotation / Order Summary" and "This document is not a tax invoice." Draft PDFs are labelled DRAFT and have no payment link. Files are downloaded through authenticated or token routes, not a public predictable path.

Validity is 15 times 24 hours from the server issue timestamp. Timestamps are UTC. Labels use Asia/Kolkata. At and after `expires_at` the finance link cannot be used to pay, the quote is expired, and the amounts remain. HR can return the campaign to draft and submit again. That creates a new version at current prices. The old row is kept.

## Finance link

The link is `/pay/{token}`. The token is 32 random bytes, stored as a SHA-256 hash. An encrypted copy lets HR reprint the current link. Regenerating a link revokes the previous token. Previously downloaded PDFs then contain a link that no longer pays. Access logs record `/api/v1/finance/redacted` rather than the token. Audit metadata does not include it. The finance page does not create an HR session and does not list employees, vendors or procurement cost.

Unpaid edit explains that the quotation and link will be cancelled. If `payment_operations` has a pending or captured row, the edit is refused. Phase 11 does not insert those rows and does not call Razorpay. Phase 12 should write the provider attempt before checkout and reconcile it before allowing an edit.

## Tax invoices (external PDFs)

Varyaa Admin uploads externally prepared **tax invoice** PDFs after the campaign selection deadline. These are stored in `tax_invoices` with invoice number, invoice date, and a protected `file_metadata` row. **Quotation references (`QTE-…`) are order summaries and are not tax invoice numbers.**

Until Finance confirms the final numbering policy with the client/CA, normalized invoice numbers are unique **platform-wide** (`invoice_number_normalized`). Whitespace, hyphens, underscores and slashes are stripped before comparison; matching differs only by spacing or punctuation is rejected.

Companies download tax invoices from **Finance & Reports** (`/app/workspace/finance`). An `invoice.ready` dashboard notice is recorded when an invoice is uploaded.

## Local checks

Seed, then open `/app/workspace/campaigns`, complete a draft of at least 10 recipients with two gifts in each assigned band, save billing, and submit. The fictional fixture must be present or submit stops. Download the PDF from the campaign or from the finance link. Do not treat the PDF as a tax invoice.

The arithmetic fixture used in tests is gift subtotal INR 17,000, delivery INR 1,000, taxable INR 18,000, illustrative GST INR 3,240, total INR 21,240. That is not the production default.
