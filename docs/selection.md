# Employee gift selection

Local development only. Client design approval and production deployment authorisation remain pending. No external email, WhatsApp message, delivery OTP, or payment call is made.

## Eligibility

The recipient session email is the only identity. The browser cannot submit another person's email, recipient id, or entitlement. An invitation may name a campaign reference; it does not skip the email code or the participation check.

A person can choose only when the campaign is live, the selection deadline has not passed, the participation is active, and the funded row is still `funded`. Pending late joiners, swapped-out employees, cancelled campaigns, settled entitlements, and expired selection are refused. A funded late joiner uses that person's own quotation. Existing participants keep their original entitlement.

After the deadline, a new sign-in can still open order history and Help. It cannot create a selection.

## Collection and privacy

Gifts come from the quotation pool whose frozen price equals the funded entitlement. The current catalogue is not substituted. Recipient JSON omits prices, budgets, procurement, vendor, GST, and other employees. Home addresses live in `private_deliveries` and are not returned to HR, exports, or logs.

Category chips are shown when at least six eligible gifts are returned. The collection does not repeat the stock-reselection footer. The support sentence for an unsupported PIN is: "Sorry, we don't deliver to this PIN code yet. Please contact 9511461158."

## Confirmation

Choose, delivery, and confirm happen before the selection is binding. The confirmation transaction locks the campaign and the funded row, checks the gift, variant, stock, and delivery, writes one snapshot and one order, and consumes the entitlement. The order status is Selected. Repeating the same confirmation returns that order. A different gift, a second tab, or a concurrent swap or cancellation cannot create a second order.

Office delivery copies the saved office. The employee cannot switch it. Digital gifts do not collect a home address. Varyaa arranges digital fulfilment manually.

## Stock and commitment

Marking a selected product unavailable before the order reaches Order confirmed flags re-selection, keeps the historical gift, and opens one stock exception. The employee may confirm one replacement from the same collection. The order reference and entitlement stay the same.

The first status of Order confirmed, Packed, Out for Delivery, or Delivered sets `committed_at`. Moving the status backward does not clear it and does not reopen selection. Later stock problems are escalated for manual admin handling. This phase exposes that status change only as the Phase 15 boundary. It does not send reminders or delivery codes.

A confirmed gift is not unused principal. An open re-selection stays selected and is not an unclaimed balance.

## Manual invitations and reminders (Phase 15C)

Varyaa Admin records invitations and selection reminders manually. Copying a template or opening the simulated WhatsApp preview does not change status. Only **Mark as sent** writes `recipient_communication_state` and `communication_events`, with operator attribution and optional idempotency keys to prevent duplicate records.

Invitation and reminder messages include the recipient name, company, inclusive deadline label, `/login/recipient` URL (optional `ref` query names the campaign only), and “Powered by Varyaa.” Links never bypass email OTP or eligibility. HR sees invitation Pending/Sent and reminder counts on the participation screen; HR cannot send invites or reminders. Localhost login URLs are for development fiction only.

Reminder guidance uses 7, 3 and 1 day windows clipped to shorter campaigns. Already-selected funded recipients are excluded from ordinary selection reminders. Unfunded, superseded, settled, expired, or unverified contacts are excluded from Admin actions.

## Thank-you

After confirmation the employee can submit one predefined note: "Thank you for this thoughtful gift. I really appreciate it!" The HR participation screen for that company shows the count and the note. Another company does not.
