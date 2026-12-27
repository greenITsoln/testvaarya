# Campaign drafts

Phase 10 stores company campaign drafts in PostgreSQL. The demonstration wizard at `/app/company` is unchanged. The signed-in company uses `/app/workspace/campaigns`.

A draft receives a `VRY-YYYY-NNN` reference on first save. The year is the Asia/Kolkata year. The sequence lives in `campaign_reference_counters` and is safe for concurrent creates. Repeating the same `Idempotency-Key` returns the original draft.

The wizard has six steps: Details, Branding, Recipients, Gifts, Billing and Payment. Payment stays disabled until the campaign is awaiting payment. A returning company with a saved logo, a saved greeting and a current reusable placement approval skips Branding, leaving five steps. Edit branding puts the step back. The server rejects moving past branding while a logo is waiting for approval.

## Deadline

Instants are stored and returned in UTC. Business dates use Asia/Kolkata. The default selection day is seven calendar days after a future confirmed payment and is not anchored to the day the draft was created. Until payment, the API labels that projection as an estimate. An explicit date must be today or later in Kolkata. The selection day is inclusive and ends at the next local midnight. Estimated arrival is five to eight calendar days after the selection day. If the occasion cut-off is before the selection day or the end of the arrival window, the API returns a festive warning. This phase does not take payment or move the campaign to Live.

## Budget

Resolution order:

1. Explicit campaign override.
2. Imported recipient budget band, unless the draft sets `excludeImportedDefaults`.
3. Campaign budget group allocation.
4. Campaign-wide default band.

Department is not used. Changing a group or the campaign default does not change recipient master rows or existing overrides. Clearing an override restores the inherited band. Disabled bands are rejected and do not fall through to a lower source. The draft gift subtotal is the sum of resolved paise. The browser total is ignored. GST and delivery are not included. The label is "Draft gift subtotal".

The checked example is 8 recipients at INR 1,500 and 2 at INR 2,500, which is INR 17,000. Moving one INR 1,500 recipient to an explicit INR 2,500 override makes INR 18,000.

## Gifts and unclaimed preference

Each assigned band needs two distinct active in-stock products at that exact band before the draft is ready. Two variants of one product count once. HR may exclude eligible products and restore them. Products from another band are rejected. Stock is read again when the draft is opened and when readiness is checked. Nothing is substituted.

"If a gift is unclaimed" is `voucher` or `refund`. The stored baseline is voucher. Refund means a later manual return. This phase does not buy vouchers, send them, or refund money. An explicit screen with no default is still waiting for client confirmation.

## Duplication and readiness

Duplicate creates a new draft and reference. It copies settings, occasion, branding references, greeting, delivery, budget configuration and still-available gift exclusions. Recipient copy is optional and off by default. Inactive recipients are left out. Approvals, payments, quotations, invoices, selections, orders and message history are not copied. The original row is not changed. A past explicit deadline becomes the standard seven-day estimate.

Readiness checks membership, details, office PIN, deadline, branding approval, at least ten active recipients, a resolved band for each, two gifts per assigned band, the unclaimed preference and the current version. A passing draft says "Ready for billing and review" and stays `draft`. Submission calls that same check again inside the quotation transaction, then checks billing and commercial pricing. See [finance.md](finance.md).

Owners and HR managers can change drafts. Viewers can read. Another company's campaign returns not found. A non-draft status is rejected. Updates send `version` and receive 409 when another session saved first.
