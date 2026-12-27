# Post-payment participation

Phase 13 lets authorised company users correct contacts, swap unselected people and add late joiners. Varyaa Admin extends deadlines, cancels paid campaigns and records a manual voucher or refund. Nothing in this phase calls Razorpay, sends a refund, or buys a voucher.

Commercial delivery, GST, unused-amount tax treatment and refund calculation remain pending in `docs/DECISIONS.md`. Local tests use the explicit `local_fixture` pricing profile. That profile is rejected in production. The arithmetic example below is a test input, not a default.

## Edit contact

On a live or selection-closed campaign, an owner or HR manager with a fresh sign-in code can change the campaign email or phone. The API checks the format, company ownership and duplicate campaign identity. The funded paise and any confirmed gift stay as they are. No payment is created.

The recipient master row is not rewritten. Ordinary directory edits therefore do not flow into a paid campaign. Another company's recipient with the same email is rejected rather than updated.

A changed email is unverified. Recipient login on the new address records verification and then opens that campaign. The previous address loses this campaign: its recipient session for this campaign reference is revoked and open recipient login codes are invalidated. A session for a different campaign reference remains.

## Swap

Swap is allowed only while the campaign is live and before the selection deadline. The original participant must be funded and must not have a confirmed gift. The replacement must be active, in the same company, in the same budget band, and not already participating. The replacement receives the existing entitlement. The original funded row becomes `superseded` and the participant row becomes `replaced`. There is no Remove action for a paid participant.

The campaign row is locked, then the funded row. A simultaneous gift confirmation locks the same funded row, so only one of the two can commit.

## Late joiners and incremental payment

HR can add one or more active company recipients before the same deadline. Every active budget band is offered. Amounts come from `budget_bands`, not from the request. A band already in the settled gift pool needs two frozen gifts. A new band needs two current eligible gifts and an explicit gift-collection confirmation. Those products are snapshotted on the new quotation only.

Until capture, the new people are pending. They cannot select a gift and they are not funded. The original campaign stays live. Its quotation, payment time and deadline stay as they were.

The incremental quotation uses `finance.Calculate` and the current pricing profile. For the local fixture changed to delivery INR 200 and 18 percent GST, two additions of INR 1,500 and INR 2,500 price as:

| Line | Paise |
| --- | ---: |
| Gift subtotal | 400000 |
| Delivery | 20000 |
| GST on 420000 | 75600 |
| Additional total | 495600 |

An original illustrative payment of 2124000 paise plus that capture is 2619600 paise. Restore the normal local fixture after the test. Do not store INR 200 as the product default.

Capture checks the provider, order, paise, INR, quotation version, expiry, batch and campaign state. It funds only the new entitlements. A wrong amount, second capture, expired quotation, missed deadline or cancelled campaign is stored for review. Captured funds are not discarded and are not refunded.

## Deadline, cancellation and unused principal

`go run ./cmd/varyaa close-deadlines` evaluates every live campaign whose stored deadline has passed. It is repeatable. Funded unclaimed people become expired. Selected people stay selected. Pending late joiners and superseded swap rows are excluded. The unused principal is the sum of the expired entitlements, taken from the funded snapshot rather than today's catalogue price.

Admin may set a later Asia/Kolkata selection day. The arrival window is recalculated as five to eight days after that day. Expired unselected people who are not settled return to funded. Confirmed gifts and settled entitlements stay locked.

Cancellation is Admin-only. It stops new selection, cancels unpaid quotations and revokes their finance links. Settled quotations, captures and the ledger remain. A capture that arrives after cancellation is an exception, not a new entitlement.

A manual settlement must use the campaign's stored preference (`voucher` or `refund`). Completion requires the configured pricing profile, an external reference, and an amount that matches whole outstanding entitlements without exceeding them. One settlement is stored per campaign. The local fixture is enough for a local test and is labelled as fictional. It does not move money.

## Phase 14 boundary

`GET .../selection` reports whether a participant is funded, eligible, swapped, on a live campaign, past the deadline, already confirmed, settled, or reopened by an extension. `POST .../selection-commit` locks one funded row and writes one `gift_commitments` row. The employee gift catalogue, private delivery, and order are described in [selection.md](docs/selection.md).
