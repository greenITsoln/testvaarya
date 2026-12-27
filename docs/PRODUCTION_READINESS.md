# Production readiness

Nothing in this list is approved for production. Local development authorisation does not change client design approval or production deployment authorisation. Both remain PENDING in `docs/DECISIONS.md`.

| Item | Class | Responsible | Verification | Status |
|---|---|---|---|---|
| Railway API service, `PORT`, health checks | Pending infrastructure configuration | Operator | Deploy only after authorisation. `GET /livez` and `GET /readyz`. | Not done |
| Cloudflare Pages build and `web/public/_redirects` | Pending infrastructure configuration | Operator | Deep link `/how` returns the SPA. | Not done |
| Managed PostgreSQL and `DATABASE_URL` | Pending infrastructure configuration | Operator | Production URL is not localhost. Migrations applied once. | Not done |
| Persistent `FILE_ROOT` volume | Pending infrastructure configuration | Operator | Invoice and logo files survive a new container. | Not done |
| DNS for the app and API origins | Pending infrastructure configuration | Client and operator | HTTPS `WEB_ORIGIN` and `PUBLIC_API_ORIGIN`. | Not done |
| AWS SES domain, IAM, sandbox exit | Pending infrastructure configuration | Operator | One login OTP to an approved mailbox. No campaign mail. | Not done |
| Razorpay live keys and webhook signature | Pending infrastructure configuration | Client and operator | Test mode first. Live mode only after sign-off. | Not done |
| Invoice numbering boundary | Pending business confirmation | Finance and client | Keep platform-wide uniqueness until a written alternative. | Unconfirmed |
| GST, delivery rates, unused-amount policy | Pending business confirmation | Client and CA | Production rejects `local_fixture`. | Unconfirmed |
| Payment confirmation email (item 25) | Pending business confirmation | Client | Held. Dashboard alerts do not replace it. | Held |
| Delivery OTP (item 16) | Approved exclusion | Client | `docs/scope/S29.md` and `docs/DECISIONS.md`. Standard tracking only. | Excluded |
| Legal copy, branding, trademark | Pending business confirmation | Client and counsel | Design approval is PENDING. `copy8` headline is not adopted. | Unconfirmed |
| Backup retention and a production restore | Pending production verification | Operator | Local disposable drills passed. Retention period is unapproved. | Not done |
| Staging load of about 100 users | Pending production verification | Operator | Local check was 24 in-process `/readyz` calls, not capacity. | Not done |
| Security review beyond automated tests | Pending production verification | Operator | No independent penetration test (`docs/scope/S29.md`). | Not done |
| Production deployment authorisation | Pending business confirmation | Project owner | Dated line in `docs/DECISIONS.md`. | PENDING |

Stack detail stays in `docs/deployment.md`. Do not copy secrets into this file.
