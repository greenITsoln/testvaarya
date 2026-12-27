# Payments and campaign activation

Phase 12 adds Razorpay Standard Checkout boundaries and a local simulator. The simulator and the automated fixture provider are the only providers exercised in this phase. No test here calls `api.razorpay.com`. Real Razorpay Test Mode and live capture are still pending. This is not provider certification.

## States

```text
Awaiting payment
  -> pending confirmation   (order created, or browser signature accepted)
  -> failed / retryable    (provider failed or checkout abandoned after the provider showed no capture)
  -> manual review         (authenticated capture that must not be applied)
  -> paid                  (one effective capture)

Campaign: awaiting_payment -> live
```

A failed or abandoned attempt leaves the campaign in `awaiting_payment`. A later failure does not downgrade `live`. There is no Scheduled status.

## Order creation

HR (owner or HR manager) and a finance capability can create an order. A viewer, another company, or a caller without a membership cannot. The amount is the quotation `total_paise`. INR 21,240 is 2,124,000 paise. The browser total is ignored.

The database transaction ends before the provider call. A definite provider rejection marks the attempt failed and can be retried. A timeout or ambiguous result marks it `uncertain` and does not open a second order. Pay Now reuses an open pending order.

## Checkout and webhooks

Razorpay mode returns only the public key id, order id, paise amount, currency and billing prefill. The key secret and webhook secret stay on the server. Varyaa does not collect card numbers, UPI PINs or CVV. Checkout methods come from the provider, not from a hardcoded list.

`POST /api/v1/webhooks/razorpay` verifies `X-Razorpay-Signature` against the raw body and the webhook secret, using the documented HMAC-SHA256. An invalid signature returns 400 and writes nothing. A missing `X-Razorpay-Event-Id` is rejected. The browser Checkout signature is `order_id|payment_id` with the key secret. A valid browser signature only sets pending confirmation.

An authenticated `payment.captured` event locks the campaign, then the quotation. It checks the stored order, paise amount, INR, quotation version, expiry, cancellation and campaign state. One transaction records the event, effective capture, ledger credit, settled quotation, live campaign, selection deadline, funded participation rows, revoked finance capability, one `payment.confirmed` alert, one outbox row and one `campaign.activated` audit. A repeated event id, the same payment id on another event, or a second delivery of the same capture does not add another credit or activation.

Captured funds that do not match the current issued quotation are stored as a non-effective capture when the currency is INR, plus a `payment_exceptions` row. That includes the wrong amount, a superseded or cancelled quotation, a payment after an unpaid edit, an expired quotation, and an explicit selection date that is already in the past. Nothing is refunded automatically. Refund and dispute ids are stored separately.

An incremental quotation, created for late joiners in Phase 13, can add a ledger credit for that quotation only. Capture does not change `live` back to another status, does not replace `paid_at` or `activated_at`, and does not replace the selection deadline. A capture after the deadline or after cancellation is stored for manual review and does not fund the new recipients. See [participation.md](docs/participation.md).

## Unpaid edit

Before an edit, the server asks the provider about an open order. A created order with no captured or authorized payment is marked abandoned, the quotation is cancelled, and finance links stop paying. An uncertain attempt, a captured payment, or a provider error blocks the edit. The edit and the webhook lock the campaign and then the quotation.

## Deadline

The confirmed capture timestamp is the payment instant. The default selection day is seven calendar days later in Asia/Kolkata, ending at the next local midnight. A valid explicit date replaces that default. Arrival stays five to eight calendar days after the selection day. Labels use Asia/Kolkata.

## Local simulator

With `APP_ENV=development` or `test` and `PAYMENT_PROVIDER` unset, the API uses the simulator. No Razorpay credentials are required.

```powershell
docker compose up -d --wait
cd api
go run ./cmd/varyaa migrate
go run ./cmd/varyaa seed
go run ./cmd/varyaa
```

Open the submitted campaign and choose Pay now. The local dialog can complete, fail, cancel or delay. Delay leaves pending confirmation; use Refresh status. The same dialog is on `/pay/{token}`. Production does not register these routes. `RAZORPAY_HTTP=enabled` is refused outside production, so this phase cannot send a real order.

## Razorpay configuration still to validate

Set these only on the server, never in `VITE_` variables:

- `PAYMENT_PROVIDER=razorpay`
- `PAYMENT_MODE=test` or `live`
- `RAZORPAY_KEY_ID` (`rzp_test_` or `rzp_live_` to match the mode)
- `RAZORPAY_KEY_SECRET`
- `RAZORPAY_WEBHOOK_SECRET`
- `RAZORPAY_ACCOUNT_ID`

Production rejects the simulator, fixture provider, fictional secrets and `local_fixture` pricing. A missing value fails startup. It does not fall back to the simulator.

Before any real Test Mode check, an authorised operator must enable outbound HTTPS, register the webhook URL with Razorpay, and confirm a captured test payment. That work is not done in Phase 12. Phase 13 can reuse order purpose `initial` versus `incremental` without reactivating a live campaign.
