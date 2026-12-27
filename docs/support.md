# Help and support issues

Persistent PostgreSQL issues for HR (`source=hr`), recipients (`recipient`) and public login help (`public`).

- Topics: damaged gift, wrong gift, missing item, delivery problem, cannot log in, other.
- Statuses: open, in progress, resolved (manual admin workflow).
- References: `SUP-YYYY-NNN` via `support_reference_counters`.
- Optional evidence: up to five private PNG/JPEG/WebP photos (2 MB each) in `support_issue_attachments` with opaque storage keys.
- Admin private notes: `support_issue_notes`; never returned to HR or recipients.
- Dashboard alert: `issue.opened` once per issue (`dashboard_alerts` unique on entity).
- Public abuse: five submissions per hour per IP; duplicate email+category within 24 hours returns the existing reference.

API routes are under `/api/v1/public/support/login-help`, `/api/v1/companies/{id}/support/issues`, `/api/v1/recipient/support/issues`, and `/api/v1/admin/support/issues`.