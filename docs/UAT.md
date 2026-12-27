# Manual UAT

Client design approval and production deployment authorisation are PENDING. These scenarios are for a local or authorised staging run with fictional data. Actual result and acceptance stay pending until a person runs the scenario. Do not treat an automated test as this sign-off.

Roles: Public, Company HR, Recipient, Varyaa Admin.

| ID | Role | Prerequisites | Steps | Expected result | Actual result | Status |
|---|---|---|---|---|---|---|
| UAT-01 | Public | Web on `http://127.0.0.1:5199` | Open `/`. Read the headline, subline, and footer tagline. Open `/gifts` and `/enquiry`. | Headline is “One gift for each person. A choice for everyone.” Tagline is only in the footer. Enquiry requires name, email, phone, company, and an interest. | | Pending |
| UAT-02 | Company HR | Mailpit on `127.0.0.1:18025`. Empty fictional company. | Register at `/login/company?live=1`, enter the emailed code, open the workspace. | Session starts only after the code. Wrong code does not sign in. | | Pending |
| UAT-03 | Company HR | Signed in. `fixtures/ten.csv`. | Import the file, fix or reject invalid rows, create a campaign with two gifts in the used band. | Import does not store a private home address for HR. The band cannot be submitted with fewer than two in-stock gifts. | | Pending |
| UAT-04 | Company HR | Ready draft. Local fixture pricing only. | Review the quote, submit, pay with the local simulator. | Campaign becomes Live. The quote is not a tax invoice. No live Razorpay call. | | Pending |
| UAT-05 | Recipient | Live campaign and a funded email. | Sign in at `/login/recipient`, choose one gift, confirm. Repeat confirm. | One order. The second confirm does not create another order. Commercial totals are not shown. | | Pending |
| UAT-06 | Varyaa Admin | Same order. | Filter orders by company and campaign, clear filters, download the label PDF, set a delivery status. | Filters change the rows and the export. HR still cannot see the home address. | | Pending |
| UAT-07 | Varyaa Admin | Live funded recipient who has not chosen. | Copy the invite, mark it sent, then mark one reminder sent. | HR sees Sent and the reminder count. Copying alone does not change status. | | Pending |
| UAT-08 | Varyaa Admin and Company HR | Selection deadline passed. | Upload two different invoice PDFs. Download as that company. Try another company. | Numbers are required, trimmed, and unique across the platform. The other company cannot download the file. | | Pending |
| UAT-09 | Company HR and Varyaa Admin | Live or closed campaign. | Open the company dashboard and `/internal/admin/alerts`. Open one alert. | The HR link opens the related campaign. A company user cannot read admin alerts. | | Pending |
| UAT-10 | Public and Recipient | No session, then a recipient session. | Submit Help with a photo. Sign out. | The photo is not public. After sign-out the session no longer loads. | | Pending |
| UAT-11 | Company HR | Phone-width browser. | Repeat UAT-02 and the campaign list. | No horizontal page overflow. Labels remain attached to fields. Empty submit is blocked. | | Pending |
| UAT-12 | Company HR | Second fictional company. | Request the first company’s recipients, invoice, and order. | Those records are not returned. | | Pending |

Automated evidence already recorded for the same behaviour is in `docs/TRACE.md`. It does not fill the Actual result column.
