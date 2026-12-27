# Authentication

Phase 06 adds database-backed registration, email OTP, admin TOTP, and cookie sessions. The demo at `/demo.html` stays isolated. The production build does not include demo role switching or simulated codes.

## Registration

`POST /api/v1/auth/register` accepts the legal company name, HR name, work email, and phone. Display name, website, designation, and company size are optional. An empty display name becomes the legal name. GSTIN is rejected. Terms, Privacy, and Data Processing must be accepted. The API records consent version `2026-12-26`, the user, and the timestamp only after the email code is verified.

The company, user, owner membership, and three consent rows are inserted in one transaction. A repeated or concurrent registration cannot create a second company for the same email. Responses before verification do not say whether the email already exists.

## Email OTP

Codes are six cryptographically random digits, valid for 10 minutes, and single use. Five wrong attempts lock the challenge. A new code can be requested after 60 seconds and supersedes the previous code. Each email and purpose allows five sends per 15 minutes. Each IP allows 20 sends per 15 minutes. Outside production, a loopback peer may send `X-Varyaa-Local-Client` with 8–64 safe characters so one local test run does not share that IP bucket. The header is ignored for every other address and in production. Enquiries use the same client identity, with five submissions per identity per hour. Verification locks the challenge row and consumes it once.

The database stores HMAC-SHA256 values built with `OTP_PEPPER`, the purpose, and the email. API responses and logs do not contain the code. Purposes are `register`, `company_login`, `recipient_login`, and `sensitive`.

Company users only receive a session for an active owner, HR manager, or viewer membership. Recipients are checked for an eligible campaign only after the code is accepted. With no eligible campaign the response is exactly `No campaign exists for this email.` and no session is created. Eligibility is read from funded campaign participation. Platform admin is `users.platform_role = platform_admin` and uses password plus TOTP. Company and recipient routes reject that role's absence with `401` or `403`. HR exports do not include private home addresses.

## Sessions

The session cookie `varyaa_session` is HttpOnly. `Secure` is set in production. Company and recipient cookies use `SameSite=Lax`. Admin cookies use `SameSite=Strict`. The database stores HMAC-SHA256 of the opaque token using `SESSION_SECRET`. A matching CSRF token is issued once for that session, stored as a hash plus an encrypted copy, and returned again on later session reads. Sign-out and other session mutations must send that same token. It is not stored in `localStorage`.

Signing in rotates any presented session. Sign out revokes that session. Sign out of all devices revokes every session for the user.

| Audience | Lifetime |
| --- | --- |
| Company, Keep me signed in | 14 days from the last request. The checkbox defaults to on. |
| Company, checkbox cleared | 12 hours, browser session cookie. |
| Admin | 24 hours from sign-in, not extended by activity. |
| Recipient | Campaign deadline. After the deadline, a new sign-in can allow tracking and Help for 24 hours without reopening gift selection. |

Sensitive company changes require a fresh OTP. `POST /api/v1/me/sensitive-check` returns 204 for 10 minutes after `POST /api/v1/auth/sensitive/verify`, and 403 otherwise. Billing, GSTIN, team, and login-email changes in later phases call this gate.

## Admin

There is no public admin registration and no admin tab on the public login screen. The sign-in route is `/internal/admin/login`. The primary credential is stored with Argon2id. The authenticator secret is encrypted with AES-GCM using `TOTP_ENCRYPTION_KEY`. A code for the current or previous 30-second step is accepted once; reuse returns `totp_replay`.

Local bootstrap, for `APP_ENV=development` only:

```powershell
$env:ADMIN_EMAIL = 'ops@varyaa.local'
$env:ADMIN_BOOTSTRAP_PASSWORD = '<12+ characters with a letter and a number>'
go run ./cmd/varyaa admin-bootstrap
```

The command prints the authenticator URL and eight recovery codes once. Recovery at `/internal/admin/recovery` requires the password and one unused recovery code, replaces the authenticator secret, and opens a session only after a code from the new secret.

## Email adapters

| `EMAIL_PROVIDER` | Use |
| --- | --- |
| `mailpit` | Local development. SMTP `127.0.0.1:11025`. Inbox http://127.0.0.1:18025. |
| `memory` | Automated tests. Not accepted for development or production. |
| `ses` | Production only, through the AWS SDK for Go. There is no fallback to Mailpit or memory. |

Start the local inbox with `docker compose up -d --wait` from the repository root.

## AWS SES checklist

This is an operator step after production deployment is authorised. Phase 06 does not create AWS resources or send external mail.

1. Verify the sender domain in SES without changing existing MX records.
2. Publish the SES SPF, DKIM, and DMARC values only after client approval, preserving current mail records.
3. Move the account out of the SES sandbox for the intended recipients.
4. Create an IAM credential limited to `ses:SendEmail` for the API task.
5. Set `APP_ENV=production`, `EMAIL_PROVIDER=ses`, `AWS_REGION`, and `SES_FROM`.
6. Confirm startup rejects Mailpit, memory, local database URLs, and placeholder secrets.
7. Send one OTP to an approved test mailbox and confirm the message. Do not use that check as a campaign or payment mailer.
