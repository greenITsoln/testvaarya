# Company access

Company settings, team roles, offices, billing defaults, branding, and private files use the Phase 06 session. The demo at `/demo.html` is unchanged.

## Permission matrix

These defaults cover actions the scope does not list one by one.

| Action | Owner | HR Manager | Viewer / Auditor | Varyaa Admin |
| --- | --- | --- | --- | --- |
| Read company profile and greeting | Yes | Yes | Yes | Yes, for recovery |
| Change legal name, display name, website, size, greeting, logo | Yes | No | No | No |
| Read team | Yes | Yes | Yes | Yes |
| Add, change, deactivate memberships, make Owner | Yes, with a fresh OTP | No | No | Recovery only |
| Read offices | Yes | Yes | Yes | No |
| Add or change offices | Yes | Yes | No | No |
| Read billing, including GSTIN | Yes | Yes | Address only, GSTIN hidden | No |
| Change billing or GSTIN | Yes, with a fresh OTP | Yes, with a fresh OTP | No | No |
| Download a company file | Yes | Yes | Yes | No |

A pending teammate cannot call these APIs. They sign in with the existing email OTP at `/login/company?live=1`. That verification activates the membership. There is no separate invitation email.

The last active Owner cannot be demoted or deactivated. Promoting a teammate does not remove the current Owner. Two requests that would remove the final Owner both fail.

Varyaa Admin can search a company, change the HR contact user, and restore an Owner. The reason is stored in the audit log. Admin is not signed in as the company and is not given employee or procurement data.

## Offices and PINs

A company can have three active offices. Deactivated offices stay in the database so later campaigns can keep the reference. PIN checks use `area.Policy`. Development and tests use an explicit fixture (`226001` and `226010`, or `SERVICE_PINS`). That fixture is not a client-approved service area. Production rejects every PIN until Phase 08 stores an approved list.

## Files

Logos are PNG, JPEG, or WebP, checked from the file bytes, up to 2 MB. The storage key is random. Bytes live under `var/files` locally, or in memory during tests. Downloads require a company membership and never return a filesystem path. Replacing a logo increments `logo_revision` and clears placement approval.

## URLs

- Company workspace: http://localhost:5173/app/workspace
- Admin company recovery: http://localhost:5173/internal/admin/companies

Open the workspace after a live company sign-in. The demo company screens stay on `/app/company`.
