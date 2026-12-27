# Catalogue, settings and enquiries

The public site at `/gifts` and `/enquiry` stays on the isolated demonstration unless `?live=1` is present. The production build of those pages still needs the live query until the demo entry is separated further; the API itself never returns procurement fields on public routes.

## Visibility

| Audience | Sees | Does not see |
| --- | --- | --- |
| Public | Name, description, band label, occasions, variants, bundle, stock, published images | Price, procurement cost, vendor, vendor SKU, HSN, GST, notes |
| Company HR | Public fields plus approved campaign price in paise | Vendor and procurement cost |
| Recipient | No catalogue entitlement in this phase | Prices and budgets |
| Varyaa Admin | Full product and settings records | — |

## Commands

Apply migrations with the API, then load fictional local fixtures. This refuses `APP_ENV=production` and does not overwrite an existing SKU, band amount, occasion, or PIN.

```powershell
cd api
go run ./cmd/varyaa seed
```

The fixture bands are INR 1500, 2500, 5000 and 10000. PIN codes `226001` and `226010` are labelled local fixtures, not a client-approved service area. Office validation reads the same `service_pins` table. An empty table means the area is not configured.

## URLs

- Public catalogue: http://localhost:5173/gifts?live=1
- Admin catalogue: http://localhost:5173/internal/admin/catalogue
- Platform settings: http://localhost:5173/internal/admin/settings
- Enquiries: http://localhost:5173/internal/admin/enquiries
- Alerts: http://localhost:5173/internal/admin/alerts

Enquiry follow-up statuses are New, In progress, and Closed. A new enquiry writes one dashboard alert. Campaign, payment, and issue alerts have a record function for later phases and are not fabricated here.

GST rate and unused-amount treatment stay pending. A numeric GST rate is rejected until the client and CA approve it.
