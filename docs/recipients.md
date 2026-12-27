# Recipients and employee import

Signed-in company Owners and HR Managers manage the recipient directory at http://localhost:5173/app/workspace/recipients. Viewers can read it. A membership with the recipient role cannot open the directory. Varyaa Admin can download name, email and phone for a company. No login account is created for an imported employee.

The directory is the master list used later by campaigns. Adding one person is allowed. The ten-person minimum applies when a campaign is submitted, which is a later phase. This phase does not submit campaigns, take payment, or record gift choices.

## Fields

| Column | Required | Notes |
| --- | --- | --- |
| employee_id | No | Stored as text, including leading zeros. Leave blank and Varyaa generates an internal reference such as `R` plus 12 hex characters. Duplicate supplied IDs in the same company are rejected, including case and surrounding spaces. |
| name | Yes | |
| email | Yes | Compared in lower case within the company. The same email may exist in another company. |
| phone | Yes | 10 to 15 digits. Leading zeros are kept. A leading `+` country code is allowed. |
| budget_group | Yes | Comes from the file or the form. It is not limited to Team, Executive, Manager or Leadership. This is the budget allocation field. |
| department | No | Informational only. It is not the budget field. |
| active | No | Blank means active. Use yes or no. |
| band | No | An active platform band id, label, or rupee amount such as 1500. Unknown bands are rejected. |
| address_line_1, address_line_2, city, state, pin | No | HR-supplied address for individual delivery. Leave every address cell blank for office delivery. If any address value is present, line 1, city, state and a serviceable 6-digit PIN are required. |

Date of birth and joining date are not collected.

Employees will later be able to enter a private home address. That address is not written back to this directory, not shown to HR, and not included in exports.

## Template

Download CSV or Excel from the recipients screen, or call:

- `GET /api/v1/companies/{id}/recipient-template.csv`
- `GET /api/v1/companies/{id}/recipient-template.xlsx`

The file has the header row and exactly one example row (`EXAMPLE ONLY`, `example@example.com`). That unchanged example is ignored. A real employee whose row is different, even if it looks similar, is validated normally.

## Import

1. Upload a `.csv` or `.xlsx` file. The server parses it. Nothing is inserted yet.
2. Review the filename, data-row count, valid rows, invalid rows, duplicates, ignored example rows, and row errors.
3. Download the error report if needed, cancel, or upload a corrected file.
4. Confirm. If every data row is valid, confirmation adds them. If some rows are invalid or duplicated, choose “Import valid rows only”. Confirmation stays disabled when there are no valid rows.
5. A repeated confirmation returns the same counts and does not insert again.

CSV accepts UTF-8, a leading BOM, quoted commas, and Windows or Unix line endings. Excel workbooks must be `.xlsx`. Legacy `.xls` is rejected. Formulas, macros, external links and embedded content are not executed. A formula-like value is a row error. Error-report cells that begin with `=`, `+`, `-`, `@`, tab or carriage return are prefixed with a quote.

Duplicates inside the file and against the same company are reported. A deactivated person is not reactivated, overwritten or merged. Edit or reactivate that record instead.

Import batches belong to one company and one user. Another company receives “not found” for the batch, its errors and its rows. Previews expire after 24 hours. Row payloads for finished batches are removed 24 hours after creation.

Processing limits, which are not a cap on how many recipients a company may store:

- Upload size: 2 MB
- Decompressed workbook: 20 MB
- Internal workbook files: 64
- Data rows in one file: 5,000

## Permissions

| Action | Owner | HR Manager | Viewer | Recipient role | Varyaa Admin |
| --- | --- | --- | --- | --- | --- |
| Read directory | Yes | Yes | Yes | No | Export only |
| Add, edit, activate, deactivate, import | Yes | Yes | No | No | No |
| Company name/email/phone export | Yes | Yes | No | No | Yes, by admin route |

Company export and admin export contain only name, email and phone.

## Local check

`node scripts/check.mjs 09 --full` uses the disposable `*_test` database. Fixture files in `fixtures/` are fictional. `ten.csv` and `ten.xlsx` are ten people: eight at INR 1,500 and two at INR 2,500, which is INR 17,000 of default band value before delivery and GST. Bands must already exist. `go run ./cmd/varyaa seed` creates the local 1500 and 2500 bands. The automated test inserts those bands itself.
