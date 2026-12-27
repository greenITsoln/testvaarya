package recipient

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

// ErrNeedsChoice means the file has rows that were not valid and the caller has not accepted a partial import.
var ErrNeedsChoice = errors.New("import needs choice")

// ErrNothingToImport means confirmation was requested with no valid rows.
var ErrNothingToImport = errors.New("nothing to import")

// ErrExpired means the preview is no longer open.
var ErrExpired = errors.New("import expired")

// ErrClosed means the batch was cancelled or is not waiting for confirmation.
var ErrClosed = errors.New("import closed")

// ConfirmBlocked reports conflicts found while confirming. No master rows were inserted.
type ConfirmBlocked struct {
	Result ConfirmResult
}

func (e *ConfirmBlocked) Error() string { return "import conflicts" }

// Preview parses and stores a batch. It does not insert recipient master records.
func (s *Service) Preview(ctx context.Context, userID, companyID, requestID, filename string, body []byte) (Preview, error) {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return Preview{}, err
	}
	s.cleanup(ctx)
	name := cleanFilename(filename)
	rawRows, err := Parse(name, body, s.limits)
	if err != nil {
		s.noteFailure(ctx, userID, companyID, requestID, name, err)
		return Preview{}, err
	}
	bands, err := s.activeBands(ctx)
	if err != nil {
		return Preview{}, err
	}
	emails, employees, err := s.known(ctx, s.pool, companyID, "")
	if err != nil {
		return Preview{}, err
	}
	rows, err := Classify(rawRows, bands, emails, employees, s.allow)
	if err != nil {
		return Preview{}, err
	}
	for i := range rows {
		if rows[i].Issues == nil {
			rows[i].Issues = []Issue{}
		}
	}
	total, valid, invalid, duplicate, ignored := counts(rows)
	expires := s.now().Add(s.limits.BatchTTL)
	var id string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO recipient_import_batches (
				company_id, created_by, filename, status, expires_at, total_rows, valid_count, invalid_count, duplicate_count, ignored_count
			) VALUES ($1::uuid, $2::uuid, $3, 'preview', $4, $5, $6, $7, $8, $9)
			RETURNING id::text
		`, companyID, userID, name, expires, total, valid, invalid, duplicate, ignored).Scan(&id); err != nil {
			return err
		}
		for _, row := range rows {
			payload, err := json.Marshal(row)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO recipient_import_rows (batch_id, company_id, source_row, status, payload)
				VALUES ($1::uuid, $2::uuid, $3, $4, $5::jsonb)
			`, id, companyID, row.SourceRow, row.Status, payload); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Preview{}, err
	}
	return Preview{ID: id, Filename: name, TotalRows: total, Valid: valid, Invalid: invalid, Duplicate: duplicate, Ignored: ignored, ExpiresAt: expires, Rows: rows}, nil
}

// Batch returns a stored preview for the same company.
func (s *Service) Batch(ctx context.Context, userID, companyID, batchID string) (Preview, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return Preview{}, err
	}
	return s.loadPreview(ctx, companyID, batchID)
}

// Confirm inserts the valid rows after a fresh permission and uniqueness check.
func (s *Service) Confirm(ctx context.Context, userID, companyID, batchID, requestID string, acceptValid bool) (ConfirmResult, error) {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return ConfirmResult{}, err
	}
	s.cleanup(ctx)
	var result ConfirmResult
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		var status string
		var expires time.Time
		var stored []byte
		var ignored int
		err := tx.QueryRow(ctx, `
			SELECT status, expires_at, result, ignored_count
			FROM recipient_import_batches
			WHERE id = $1::uuid AND company_id = $2::uuid
			FOR UPDATE
		`, batchID, companyID).Scan(&status, &expires, &stored, &ignored)
		if err != nil {
			return mapErr(err)
		}
		switch status {
		case batchConfirmed:
			if err := json.Unmarshal(stored, &result); err != nil {
				return err
			}
			if result.Conflicts == nil {
				result.Conflicts = []Conflict{}
			}
			return nil
		case batchExpired:
			return ErrExpired
		case batchCancelled:
			return ErrClosed
		case batchPreview:
		default:
			return ErrClosed
		}
		if !expires.After(s.now()) {
			if _, err := tx.Exec(ctx, `UPDATE recipient_import_batches SET status = 'expired' WHERE id = $1::uuid`, batchID); err != nil {
				return err
			}
			return ErrExpired
		}
		rows, err := loadRows(ctx, tx, batchID)
		if err != nil {
			return err
		}
		total, valid, invalid, duplicate, ignoredCount := counts(rows)
		_ = total
		if valid == 0 {
			return ErrNothingToImport
		}
		if (invalid > 0 || duplicate > 0) && !acceptValid {
			return ErrNeedsChoice
		}
		bands, err := loadBandsTx(ctx, tx)
		if err != nil {
			return err
		}
		var accepted []PreviewRow
		var conflicts []Conflict
		for _, row := range rows {
			if row.Status != statusValid {
				continue
			}
			conflict, err := s.recheck(ctx, tx, companyID, row, bands)
			if err != nil {
				return err
			}
			if conflict != nil {
				conflicts = append(conflicts, *conflict)
				continue
			}
			accepted = append(accepted, row)
		}
		if len(conflicts) > 0 && !acceptValid {
			result = ConfirmResult{Imported: 0, Rejected: invalid + duplicate + len(conflicts), Ignored: ignoredCount, Conflicts: conflicts}
			return &ConfirmBlocked{Result: result}
		}
		for _, row := range accepted {
			if _, err := s.insertRow(ctx, tx, companyID, row); err != nil {
				return err
			}
		}
		result = ConfirmResult{Imported: len(accepted), Rejected: invalid + duplicate + len(conflicts), Ignored: ignoredCount, Conflicts: conflicts}
		if result.Conflicts == nil {
			result.Conflicts = []Conflict{}
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE recipient_import_batches
			SET status = 'confirmed', confirmed_at = $2, result = $3::jsonb
			WHERE id = $1::uuid AND status = 'preview'
		`, batchID, s.now(), encoded)
		if err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "recipient.import", batchID, requestID, map[string]any{
			"batchId": batchID, "imported": result.Imported, "rejected": result.Rejected, "ignored": result.Ignored,
		})
	})
	if err != nil {
		var blocked *ConfirmBlocked
		if errors.As(err, &blocked) {
			return blocked.Result, blocked
		}
		if !errors.Is(err, ErrNeedsChoice) && !errors.Is(err, ErrNothingToImport) && !errors.Is(err, ErrExpired) && !errors.Is(err, ErrClosed) && !errors.Is(err, platform.ErrNotFound) {
			s.noteFailure(ctx, userID, companyID, requestID, batchID, err)
		}
		return ConfirmResult{}, err
	}
	return result, nil
}

// Cancel discards a preview that has not been confirmed.
func (s *Service) Cancel(ctx context.Context, userID, companyID, batchID, requestID string) error {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `
			SELECT status FROM recipient_import_batches
			WHERE id = $1::uuid AND company_id = $2::uuid
			FOR UPDATE
		`, batchID, companyID).Scan(&status)
		if err != nil {
			return mapErr(err)
		}
		switch status {
		case batchPreview, batchExpired:
			_, err = tx.Exec(ctx, `UPDATE recipient_import_batches SET status = 'cancelled' WHERE id = $1::uuid`, batchID)
			if err != nil {
				return err
			}
			return s.audit(ctx, tx, userID, companyID, "recipient.import_cancelled", batchID, requestID, map[string]any{"batchId": batchID})
		case batchCancelled:
			return nil
		default:
			return ErrClosed
		}
	})
}

// ErrorReport returns the CSV of row issues for a company-owned batch.
func (s *Service) ErrorReport(ctx context.Context, userID, companyID, batchID string) ([]byte, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return nil, err
	}
	preview, err := s.loadPreview(ctx, companyID, batchID)
	if err != nil {
		return nil, err
	}
	return ErrorReportCSV(preview.Rows)
}

func (s *Service) loadPreview(ctx context.Context, companyID, batchID string) (Preview, error) {
	var preview Preview
	var status string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, filename, total_rows, valid_count, invalid_count, duplicate_count, ignored_count, expires_at, status
		FROM recipient_import_batches WHERE id = $1::uuid AND company_id = $2::uuid
	`, batchID, companyID).Scan(&preview.ID, &preview.Filename, &preview.TotalRows, &preview.Valid, &preview.Invalid, &preview.Duplicate, &preview.Ignored, &preview.ExpiresAt, &status)
	if err != nil {
		return Preview{}, mapErr(err)
	}
	rows, err := loadRows(ctx, s.pool, batchID)
	if err != nil {
		return Preview{}, err
	}
	preview.Rows = rows
	_ = status
	return preview, nil
}

func loadRows(ctx context.Context, q rowQuery, batchID string) ([]PreviewRow, error) {
	rows, err := q.Query(ctx, `
		SELECT payload FROM recipient_import_rows WHERE batch_id = $1::uuid ORDER BY source_row
	`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PreviewRow{}
	for rows.Next() {
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var row PreviewRow
		if err := json.Unmarshal(payload, &row); err != nil {
			return nil, err
		}
		if row.Issues == nil {
			row.Issues = []Issue{}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Service) recheck(ctx context.Context, tx pgx.Tx, companyID string, row PreviewRow, bands []bandRef) (*Conflict, error) {
	if row.BandID != "" {
		var active bool
		err := tx.QueryRow(ctx, `SELECT active FROM budget_bands WHERE id = $1::uuid`, row.BandID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return &Conflict{SourceRow: row.SourceRow, Field: "band", Message: "Unknown budget band."}, nil
		}
		if err != nil {
			return nil, err
		}
		still := false
		for _, band := range bands {
			if band.ID == row.BandID {
				still = true
			}
		}
		if !still {
			return &Conflict{SourceRow: row.SourceRow, Field: "band", Message: "Unknown budget band."}, nil
		}
	}
	if row.PIN != "" {
		ok, err := s.allow(row.PIN)
		if errors.Is(err, ErrPINUnconfigured) || (err == nil && !ok) {
			message := "Unsupported delivery PIN."
			if errors.Is(err, ErrPINUnconfigured) {
				message = "Delivery PINs are not configured."
			}
			return &Conflict{SourceRow: row.SourceRow, Field: "pin", Message: message}, nil
		}
		if err != nil {
			return nil, err
		}
	}
	var emailActive bool
	err := tx.QueryRow(ctx, `SELECT active FROM recipients WHERE company_id = $1::uuid AND email_normalized = $2`, companyID, row.Email).Scan(&emailActive)
	if err == nil {
		message := "Email already exists."
		if !emailActive {
			message = "Email already exists. This recipient is deactivated. Edit or reactivate the existing record."
		}
		return &Conflict{SourceRow: row.SourceRow, Field: "email", Message: message}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if row.EmployeeID != "" {
		var employeeActive bool
		err = tx.QueryRow(ctx, `SELECT active FROM recipients WHERE company_id = $1::uuid AND lower(employee_id) = lower($2)`, companyID, row.EmployeeID).Scan(&employeeActive)
		if err == nil {
			message := "Duplicate employee ID."
			if !employeeActive {
				message = "Duplicate employee ID. This recipient is deactivated. Edit or reactivate the existing record."
			}
			return &Conflict{SourceRow: row.SourceRow, Field: "employee_id", Message: message}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	return nil, nil
}

func loadBandsTx(ctx context.Context, tx pgx.Tx) ([]bandRef, error) {
	rows, err := tx.Query(ctx, `SELECT id::text, label, amount_paise FROM budget_bands WHERE active ORDER BY amount_paise`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var bands []bandRef
	for rows.Next() {
		var band bandRef
		if err := rows.Scan(&band.ID, &band.Label, &band.AmountPaise); err != nil {
			return nil, err
		}
		bands = append(bands, band)
	}
	return bands, rows.Err()
}

func (s *Service) cleanup(ctx context.Context) {
	now := s.now()
	_, _ = s.pool.Exec(ctx, `
		UPDATE recipient_import_batches SET status = 'expired'
		WHERE status = 'preview' AND expires_at <= $1
	`, now)
	_, _ = s.pool.Exec(ctx, `
		DELETE FROM recipient_import_rows r
		USING recipient_import_batches b
		WHERE r.batch_id = b.id
		  AND b.status IN ('expired', 'cancelled', 'confirmed')
		  AND b.created_at < $1
	`, now.Add(-s.limits.BatchTTL))
}

func (s *Service) noteFailure(ctx context.Context, userID, companyID, requestID, entity string, cause error) {
	code := "import_failed"
	if problem, ok := AsFileProblem(cause); ok {
		code = problem.Code
	}
	_ = s.tx(ctx, func(tx pgx.Tx) error {
		return s.audit(ctx, tx, userID, companyID, "recipient.import_failed", entity, requestID, map[string]any{"code": code})
	})
}
