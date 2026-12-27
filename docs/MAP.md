# Requirement coverage • planned, not verified

| Change | Phase | Requirement |
|---|---|---|
| 01 | 04, 08, 12, 16 | Dashboard alerts Show new enquiry, submitted campaign, verified payment and new issue alerts promptly in Admin. Open the affected record from the alert. Dashboard only. No paid messaging channel is required. |
| 02 | 04, 15 | Company and campaign filters • A10 Filter the orders table by company and campaign. Carry those selections into delivery follow-up, label printing and packing lists. Clearing a filter restores the permitted records. |
| 03 | 03, 13, 16 | Empty attention state • H01 Show Needs your attention only when HR has an action. Otherwise put “Nothing needed from you” in the campaign status line. |
| 04 | 16 | Invoice reference • A17 Require the invoice number on upload. Trim whitespace and reject duplicate references before saving. Confirm the numbering boundary with Finance. Allow multiple distinct invoices for one campaign. |
| 05 | 03, 10 | Two available gifts per band • W04 Require at least two eligible in-stock gifts in each assigned band at submission. Identify the failing band and ask HR to restore options. Review stock losses after launch separately. |
| 06 | 03, 10 | Single deadline • W01 Default to seven days after verified payment. Show the choose-by date and an estimated arrival five to eight calendar days later. Recalculate relative dates after payment. Proposed release keeps immediate activation and omits scheduling. |
| 07 | 03, 10 | Audience details • W01 Default to Employees. Offer Customers and Others. When Others is selected, show a required description and reject whitespace-only entries. Hide it for other audiences. |
| 08 | 03, 10 | Returning companies • W02 Skip Branding when a saved logo and default greeting are reusable. Show five steps and an Edit branding action. Restore the approval step when the logo or applicable placement changes. |
| 09 | 03, 10 | Delivery cards • W01 Replace the dropdown with two cards. Home delivery lets the recipient enter or confirm a private address. Office delivery requires an approved saved office and a name slip on each physical package. |
| 10 | 03, 09 | One template example • H17–H20 Provide headers and one clearly marked example row. Ignore the unchanged example on import. Support CSV and Excel uploads with row-specific errors and a confirmation step before adding valid employees. |
| 11 | 03, 09 | Employee ID • H18 Make the employer’s employee ID optional in the form and file. Generate an internal unique reference when absent. Continue checking duplicate supplied IDs and email addresses within the company. |
| 12 | 04, 14 | Greeting as the main visual • R02 Lead the collection with the company logo or initials, a large greeting and card preview. Show the choose-by date and the inclusion message once. Hide category chips for small collections. |
| 13 | 04, 14 | Remove the technical footer • R02 Remove the stock re-selection explanation from the collection footer. Explain replacement steps only when an affected recipient needs to act. |
| 14 | 04, 14 | Progress indicator • R02–R05 Show Choose → Delivery → Confirm. Highlight the current stage, retain the chosen variant and show the final review before the selection becomes binding. |
| 15 | 04, 14 | Service area and invalid PIN • R04 List approved delivery areas. Validate both prefilled and newly entered PINs. When an address is outside coverage, display the approved support number and let the user correct the entry. |
| 16 | 14 | Delivery code guidance • R06/R07 Pending a scope decision. Display a delivery-code promise only if issuance, channel, verification and operating cost are approved. Keep the standard tracking message for the current release. |
| 17 | 02 | Homepage hero • P01/M01 Use one coherent image showing three gifts fanned beside a branded greeting card with a “Choose one” tag. Check mobile framing and prevent the WhatsApp control from covering the image. |
| 18 | 02 | Buyer-inclusive headline • P01 Address business owners as well as HR teams. Explain budget control, eligible collections, individual choice and Varyaa-managed fulfilment in the opening view. |
| 19 | 02 | Tagline placement Remove the tagline from the header and sidebar. Retain it in the footer, login panel and Varyaa’s applicable email signatures. |
| 20 | 02, 03, 11 | Pricing transparency • P01, P08, W05 Show the no-platform-fee statement below the hero actions, in FAQs and at quote review. List gift subtotal, delivery, GST and total before payment. Confirm rates before publishing final figures. |
| 21 | 02 | Original Varyaa identity Develop a two-leaf V beside the wordmark. Check small icon, monochrome print and gift-box seal use. The baseline includes logo samples and up to two revision rounds. Arrange trademark review before printing. |
| 22 | 02 | Colour palette Use warm ivory backgrounds, dark olive secondary elements and clay primary actions. Preserve readable contrast for supporting text, links and progress indicators. |
| 23 | 02 | Typography Use DM Sans for forms, prices, tables and body copy. Use a slightly heavier Cormorant Garamond for selected headings and verify readability on small screens. |
| 24 | 04, 12 | Launch confirmation • W06 Show the 24-hour invitation expectation after verified payment. Varyaa Admin is responsible for sending invitations within that window. Surface pending sends to operations. |
| 25 | 04, 12 | Team announcement • W06 Provide Copy message and the authenticity prompt after payment. The payment confirmation email version is conditional on approval of outbound operational email. Confirm invitation channel before using the email-specific promise. |
| 26 | 04, 15, 16 | Reminder language • H01 State that Varyaa will remind remaining employees before the deadline. Keep reminder counts read-only for HR. Admin records each manual reminder. |
| 27 | 04, 15, 16 | Invitation status • H05 Show a per-recipient Invitation column with Pending or Sent. Update it when Admin records a send. An opened WhatsApp window alone does not change the status. |
| A | 04, 15 | Admin only per person • Copy invite message, Open in WhatsApp with message + campaign login URL and Mark as sent. Same controls separately per reminder. Opening or copying never marks sent. |
| B | 04, 14 | After confirmation, offer the employee one predefined thank-you. Only their own HR representative sees the acknowledgement. |
| C | 03, 10 | Preview the uploaded employer logo on one predefined gift or packaging template. Require “I approve this logo placement” and version the approval. No realistic product rendering. |
| D | 01, 05, 17, 18 | Keep the stack, hosting, ER diagram, field dictionary and restore instructions aligned with working code. |

## Earlier screen inventory

Numbers identify the primary phases, not a requirement to reproduce superseded behaviour.

| ID | Earlier screen | Phase or disposition |
|---|---|---|
| P01 | Homepage — first arrival | 02 |
| P02 | Explore Gifts — catalogue | 02, 08 |
| P03 | Gift detail — image and variants | 02 |
| P04 | Gift detail — greeting-card gallery view | 02 |
| P05 | Gift detail — specifications expanded | 02 |
| P06 | How It Works | 02 |
| P07 | Why Varyaa | 02 |
| P08 | Frequently Asked Questions | 02 |
| P09 | Talk to Us — public enquiry | 02, 08 |
| P10 | Legal and privacy page layout | 02 |
| P11 | Public login Help | 02 |
| P12 | Public login Help — request dialog | 02 |
| L01 | Login — Company / HR | 03, 06 |
| L02 | Company registration | 03, 06 |
| L03 | Login — Recipient | 06 |
| L04 | Login — Varyaa Admin | 06 |
| L05 | Admin authenticator challenge | 06 |
| L06 | Recipient with no eligible campaign | 06 |
| H01 | Company / HR Overview | 03, 16 |
| H02 | Notifications | 16 • dashboard only |
| H03 | Campaign list | 10 |
| H04 | Campaign detail — Overview | 16 |
| H05 | Campaign detail — Recipients | 04, 15 |
| H06 | Campaign detail — Gift collection | 11 |
| H07 | Campaign detail — Orders | 15 |
| H08 | Campaign detail — Finance | 11 |
| H09 | Duplicate an unpaid campaign | 10 |
| A25 | Admin extends the paid campaign deadline | 13 |
| A26 | Admin cancels a paid campaign | 13 |
| H12 | Correct recipient contact | 13 |
| H13 | Replace an unselected leaver | 13 |
| H14 | Add a late joiner | 13 |
| H15 | Late-joiner incremental funding | 13 |
| H16 | Manual reminder schedule | 15 |
| H17 | Master recipient list | 03, 09 |
| H18 | Add or edit master recipient | 09 |
| H19 | Recipient CSV / XLSX import | 09 |
| H20 | Import validation and errors | 09 |
| H21 | Finance & Reports | 16 |
| H22 | Team & Permissions | 07 |
| H23 | Add or manage a teammate | 07 |
| H24 | Sensitive-action identity check | 06, 07 |
| H25 | Company settings and offices | 07 |
| H26 | Add or edit office address | 07 |
| H27 | HR Help & support | 16 |
| H28 | HR Help request | 16 |
| W01 | Campaign wizard — Details | 03, 10 |
| W02 | Campaign wizard — Branding | 03, 10 |
| W03 | Campaign wizard — Recipients & budgets | 03, 10 |
| W04 | Campaign wizard — Gifts & delivery | 03, 10 |
| W05 | Campaign wizard — Billing & review | 03, 11 |
| W06 | Campaign wizard — Payment & launch | 03, 11, 12 |
| W07 | Razorpay demo checkout | 12 |
| W08 | Pending payment confirmation | 12 |
| W09 | Campaign launch success | 03, 12 |
| W10 | Unpaid campaign edit confirmation | 11 |
| F01 | Finance-only payment page | 11, 12 |
| F02 | Expired quote | 11 |
| F03 | Invalidated or unknown finance link | 11 |
| F04 | Payment received | 12 |
| R01 | Recipient — My gifts | 04, 14 |
| R02 | Recipient gift collection | 04, 14 |
| R03 | Recipient gift detail | 04, 14 |
| R04 | Recipient delivery details | 04, 14 |
| R05 | Final irreversible gift confirmation | 04, 14 |
| R06 | Recipient gift confirmed | 04, 14 |
| R07 | My orders — delivery history | 04, 14, 15 |
| R08 | Recipient Help | 16 |
| R09 | Order-linked Help request | 16 |
| R10 | Account and session controls | 06 |
| R11 | Gift out of stock — re-selection | 14 |
| R12 | Selection deadline passed | 14 |
| A01 | Admin operational overview | 04, 08 |
| A02 | Companies | 07, 16 |
| A03 | Company profile and HR contact | 07 |
| A04 | Admin campaign list | 16 |
| A05 | Admin campaign details | 15 |
| A06 | Admin campaign operational update | 13 |
| A07 | Gift catalogue management | 08 |
| A08 | Gift catalogue editor | 08 |
| A09 | Stock change confirmation | 14 |
| A10 | Orders and bulk fulfilment | 04, 15 |
| A11 | Order details and status update | 15 |
| A12 | Manual substitution note | 14 |
| A13 | Procurement grouping | 15 |
| A14 | Payments and financial exceptions | 12 |
| A15 | Manual financial follow-up | 16 |
| A16 | Invoice document management | 16 |
| A17 | Upload an invoice | 16 |
| A18 | Help and issue queue | 16 |
| A19 | Issue detail and private notes | 16 |
| A20 | Public enquiry queue | 08 |
| A21 | Enquiry follow-up | 08 |
| A22 | Audit trail | 16 |
| A23 | Platform settings — tax, bands and PINs | 08 |
| A24 | Unused budgets — manual outcome | 13 |
| D01 | Screen directory and review tools | Design only |
| H01-E | Welcome to your first campaign | 03 |
| H29 | Private order details for HR | 15 |
| H30 | Recipient directory before import | 09 |
| H31 | Finance before the first quotation | 16 |
| H32 | Account menu and compact navigation | 07 |
| W11 | Scheduled campaign after payment | Excluded • scheduled launch |
| A27 | Proof for the final delivery stage | Excluded • proof gate |
| A28 | Labels and packing list | 15 |
| D02 | Compare brand directions | Design only |
| D03 | Alternate homepage typography | Design only |
| H33 | Campaign list before the first draft | 10 |
| A29 | Employees who have yet to choose | 04, 15 |
| M01 | Mobile homepage | 02 |
| M02 | Mobile HR overview | 03 |
| M03 | Mobile recipient collection | 04 |
| H34 | Viewer / Auditor overview | 07 |
| P13 | Enquiry received | 02 |
| R13 | Office delivery confirmation | 04, 14 |
| R14 | Digital gift delivery | 14 |
| W12 | Office delivery in campaign Details | 03, 10 |
| D04 | Studio typography in the HR overview | Design only |
| D05 | Studio typography in the gift pool | Design only |
| W13 | Proforma quotation and order summary | 11 |
| A30 | Office packing list | 15 |
| A31 | Printable name labels | 15 |
