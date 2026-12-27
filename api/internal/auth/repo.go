package auth

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/platform"
)

type challenge struct {
	ID           string
	Email        string
	Purpose      string
	CodeHash     string
	ExpiresAt    time.Time
	AttemptCount int
	Payload      []byte
	CreatedAt    time.Time
}

type sessionRow struct {
	ID            string
	UserID        string
	Email         string
	DisplayName   string
	PlatformRole  string
	Audience      string
	ExpiresAt     time.Time
	LastActivity  time.Time
	KeepSignedIn  bool
	SelectionOpen bool
	FreshUntil    *time.Time
	CampaignRef   string
	RevokedAt     *time.Time
	CSRFHash      string
}

type membershipRow struct {
	CompanyID   string
	LegalName   string
	DisplayName string
	Role        string
}

type repo struct {
	pool *pgxpool.Pool
}

func (r *repo) withTx(ctx context.Context, fn func(rowQuery) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := fn(tx); err != nil {
		var keep commitError
		if errors.As(err, &keep) {
			if cerr := tx.Commit(ctx); cerr != nil {
				return cerr
			}
			committed = true
			return keep.err
		}
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

func (r *repo) countSends(ctx context.Context, q rowQuery, email, purpose, ip string, since time.Time) (emailCount, ipCount int, err error) {
	if err = q.QueryRow(ctx, `
		SELECT count(*) FROM auth_attempts
		WHERE email_normalized = $1 AND purpose = $2 AND result IN ('sent', 'suppressed') AND created_at > $3
	`, email, purpose, since).Scan(&emailCount); err != nil {
		return 0, 0, err
	}
	err = q.QueryRow(ctx, `
		SELECT count(*) FROM auth_attempts
		WHERE client_ip = $1 AND result IN ('sent', 'suppressed') AND created_at > $2
	`, ip, since).Scan(&ipCount)
	return emailCount, ipCount, err
}

func (r *repo) latestSend(ctx context.Context, q rowQuery, email, purpose string) (time.Time, bool, error) {
	var created time.Time
	err := q.QueryRow(ctx, `
		SELECT created_at FROM auth_attempts
		WHERE email_normalized = $1 AND purpose = $2 AND result IN ('sent', 'suppressed')
		ORDER BY created_at DESC
		LIMIT 1
	`, email, purpose).Scan(&created)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return created, err == nil, err
}

func (r *repo) recordAttempt(ctx context.Context, q rowQuery, email, ip, purpose, result string, at time.Time) error {
	_, err := q.Exec(ctx, `
		INSERT INTO auth_attempts (email_normalized, client_ip, purpose, result, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`, email, ip, purpose, result, at)
	return err
}

func (r *repo) supersedeOpen(ctx context.Context, tx rowQuery, email, purpose string, at time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT id FROM otp_challenges
		WHERE email_normalized = $1 AND purpose = $2 AND consumed_at IS NULL AND superseded_at IS NULL
		FOR UPDATE
	`, email, purpose)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE otp_challenges SET superseded_at = $2 WHERE id = $1`, id, at); err != nil {
			return err
		}
	}
	return nil
}

func (r *repo) insertChallenge(ctx context.Context, tx rowQuery, email, purpose, codeHash, ip string, expires time.Time, payload []byte) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO otp_challenges (email_normalized, purpose, code_hash, expires_at, client_ip, payload, created_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7)
	`, email, purpose, codeHash, expires, ip, payload, expires.Add(-otpTTL))
	return err
}

func (r *repo) lockLatest(ctx context.Context, tx rowQuery, email, purpose string) (challenge, error) {
	var row challenge
	err := tx.QueryRow(ctx, `
		SELECT id::text, email_normalized, purpose, code_hash, expires_at, attempt_count, payload, created_at
		FROM otp_challenges
		WHERE email_normalized = $1 AND purpose = $2 AND consumed_at IS NULL AND superseded_at IS NULL
		ORDER BY created_at DESC
		LIMIT 1
		FOR UPDATE
	`, email, purpose).Scan(&row.ID, &row.Email, &row.Purpose, &row.CodeHash, &row.ExpiresAt, &row.AttemptCount, &row.Payload, &row.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return challenge{}, platform.ErrNotFound
	}
	return row, err
}

func (r *repo) markConsumed(ctx context.Context, tx rowQuery, id string, at time.Time) error {
	tag, err := tx.Exec(ctx, `
		UPDATE otp_challenges SET consumed_at = $2
		WHERE id = $1::uuid AND consumed_at IS NULL
	`, id, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return platform.ErrConflict
	}
	return nil
}

func (r *repo) incrementAttempts(ctx context.Context, tx rowQuery, id string) (int, error) {
	var count int
	err := tx.QueryRow(ctx, `
		UPDATE otp_challenges SET attempt_count = attempt_count + 1
		WHERE id = $1::uuid AND consumed_at IS NULL AND attempt_count < $2
		RETURNING attempt_count
	`, id, maxAttempts).Scan(&count)
	if errors.Is(err, pgx.ErrNoRows) {
		return maxAttempts, nil
	}
	return count, err
}

func (r *repo) userByEmail(ctx context.Context, q rowQuery, email string) (string, string, string, string, bool, error) {
	var id, display, role, password string
	var passwordNull *string
	err := q.QueryRow(ctx, `
		SELECT id::text, display_name, platform_role, password_hash
		FROM users WHERE email_normalized = $1
	`, email).Scan(&id, &display, &role, &passwordNull)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", "", false, nil
	}
	if passwordNull != nil {
		password = *passwordNull
	}
	return id, display, role, password, err == nil, err
}

func (r *repo) companyLoginCandidate(ctx context.Context, q rowQuery, userID string) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM memberships
			WHERE user_id = $1::uuid AND status IN ('active', 'pending') AND role IN ('owner', 'hr_manager', 'viewer')
		)
	`, userID).Scan(&exists)
	return exists, err
}

func (r *repo) companyMembership(ctx context.Context, q rowQuery, userID string) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM memberships
			WHERE user_id = $1::uuid AND status = 'active' AND role IN ('owner', 'hr_manager', 'viewer')
		)
	`, userID).Scan(&exists)
	return exists, err
}

func (r *repo) listMemberships(ctx context.Context, q rowQuery, userID string) ([]membershipRow, error) {
	rows, err := q.Query(ctx, `
		SELECT c.id::text, c.legal_name, c.display_name, m.role
		FROM memberships m
		JOIN companies c ON c.id = m.company_id
		WHERE m.user_id = $1::uuid AND m.status = 'active' AND c.status = 'active'
		ORDER BY c.legal_name, c.id
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []membershipRow
	for rows.Next() {
		var row membershipRow
		if err := rows.Scan(&row.CompanyID, &row.LegalName, &row.DisplayName, &row.Role); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	if out == nil {
		out = []membershipRow{}
	}
	return out, rows.Err()
}

type registrationInsert struct {
	Email       string
	HRName      string
	Phone       string
	Designation string
	LegalName   string
	DisplayName string
	Website     string
	CompanySize string
	RequestID   string
}

func (r *repo) insertRegistration(ctx context.Context, tx rowQuery, in registrationInsert, at time.Time) (string, string, error) {
	var userID, companyID string
	err := tx.QueryRow(ctx, `
		INSERT INTO users (email, display_name, phone, designation, platform_role)
		VALUES ($1, $2, $3, $4, 'none')
		RETURNING id::text
	`, in.Email, in.HRName, in.Phone, in.Designation).Scan(&userID)
	if err != nil {
		return "", "", mapErr(err)
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO companies (legal_name, display_name, website, company_size, phone)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id::text
	`, in.LegalName, in.DisplayName, in.Website, in.CompanySize, in.Phone).Scan(&companyID)
	if err != nil {
		return "", "", mapErr(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE companies SET hr_user_id = $2::uuid WHERE id = $1::uuid`, companyID, userID); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO memberships (company_id, user_id, role) VALUES ($1::uuid, $2::uuid, 'owner')
	`, companyID, userID); err != nil {
		return "", "", mapErr(err)
	}
	for _, consentType := range []string{"terms", "privacy", "data_processing"} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO consents (user_id, company_id, consent_type, document_version, accepted_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)
		`, userID, companyID, consentType, policyVersion, at); err != nil {
			return "", "", mapErr(err)
		}
	}
	if err := insertAudit(ctx, tx, userID, companyID, "auth.register", "company", companyID, in.RequestID, map[string]any{"consentVersion": policyVersion}); err != nil {
		return "", "", err
	}
	return userID, companyID, nil
}

type newSession struct {
	UserID        string
	TokenHash     string
	CSRFHash      string
	CSRFSealed    []byte
	Audience      string
	ExpiresAt     time.Time
	KeepSignedIn  bool
	SelectionOpen bool
	CampaignRef   string
	CreatedAt     time.Time
}

func (r *repo) insertSession(ctx context.Context, tx rowQuery, in newSession) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO sessions (
			user_id, token_hash, csrf_hash, csrf_sealed, audience, expires_at, last_activity_at,
			keep_signed_in, selection_open, campaign_ref, created_at
		) VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10, $7)
		RETURNING id::text
	`, in.UserID, in.TokenHash, in.CSRFHash, in.CSRFSealed, in.Audience, in.ExpiresAt, in.CreatedAt, in.KeepSignedIn, in.SelectionOpen, in.CampaignRef).Scan(&id)
	return id, err
}

func (r *repo) revokeHash(ctx context.Context, tx rowQuery, tokenHash string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE sessions SET revoked_at = $2 WHERE token_hash = $1 AND revoked_at IS NULL
	`, tokenHash, at)
	return err
}

func (r *repo) revokeUser(ctx context.Context, tx rowQuery, userID string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE sessions SET revoked_at = $2 WHERE user_id = $1::uuid AND revoked_at IS NULL
	`, userID, at)
	return err
}

func (r *repo) findSession(ctx context.Context, q rowQuery, tokenHash string) (sessionRow, error) {
	var row sessionRow
	err := q.QueryRow(ctx, `
		SELECT s.id::text, s.user_id::text, u.email, u.display_name, u.platform_role, s.audience,
			s.expires_at, s.last_activity_at, s.keep_signed_in, s.selection_open, s.fresh_otp_until,
			s.campaign_ref, s.revoked_at, s.csrf_hash
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
	`, tokenHash).Scan(
		&row.ID, &row.UserID, &row.Email, &row.DisplayName, &row.PlatformRole, &row.Audience,
		&row.ExpiresAt, &row.LastActivity, &row.KeepSignedIn, &row.SelectionOpen, &row.FreshUntil,
		&row.CampaignRef, &row.RevokedAt, &row.CSRFHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sessionRow{}, platform.ErrNotFound
	}
	return row, err
}

func (r *repo) touchCompanySession(ctx context.Context, q rowQuery, id string, activity, expires time.Time) error {
	_, err := q.Exec(ctx, `
		UPDATE sessions
		SET last_activity_at = $2, expires_at = $3
		WHERE id = $1::uuid AND revoked_at IS NULL AND audience = 'company' AND keep_signed_in = true
	`, id, activity, expires)
	return err
}

func (r *repo) setFresh(ctx context.Context, q rowQuery, id string, until time.Time) error {
	_, err := q.Exec(ctx, `UPDATE sessions SET fresh_otp_until = $2 WHERE id = $1::uuid AND revoked_at IS NULL`, id, until)
	return err
}

func (r *repo) revokeID(ctx context.Context, q rowQuery, id string, at time.Time) error {
	_, err := q.Exec(ctx, `UPDATE sessions SET revoked_at = $2 WHERE id = $1::uuid AND revoked_at IS NULL`, id, at)
	return err
}

func (r *repo) insertAdmin(ctx context.Context, tx rowQuery, email, display, passwordHash string, nonce, ciphertext []byte, recoveryHashes []string, at time.Time) (string, error) {
	var userID string
	err := tx.QueryRow(ctx, `
		INSERT INTO users (email, display_name, platform_role, password_hash)
		VALUES ($1, $2, 'platform_admin', $3)
		RETURNING id::text
	`, email, display, passwordHash).Scan(&userID)
	if err != nil {
		return "", mapErr(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO admin_factors (user_id, totp_ciphertext, totp_nonce, enrolled_at)
		VALUES ($1::uuid, $2, $3, $4)
	`, userID, ciphertext, nonce, at); err != nil {
		return "", err
	}
	for _, hash := range recoveryHashes {
		if _, err := tx.Exec(ctx, `
			INSERT INTO recovery_codes (user_id, code_hash, created_at) VALUES ($1::uuid, $2, $3)
		`, userID, hash, at); err != nil {
			return "", mapErr(err)
		}
	}
	return userID, nil
}

func (r *repo) adminSecret(ctx context.Context, q rowQuery, userID string) (nonce, ciphertext []byte, lastStep *int64, err error) {
	err = q.QueryRow(ctx, `
		SELECT totp_nonce, totp_ciphertext, last_step FROM admin_factors WHERE user_id = $1::uuid
	`, userID).Scan(&nonce, &ciphertext, &lastStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil, platform.ErrNotFound
	}
	return nonce, ciphertext, lastStep, err
}

func (r *repo) claimTOTPStep(ctx context.Context, tx rowQuery, userID string, step int64) error {
	tag, err := tx.Exec(ctx, `
		UPDATE admin_factors SET last_step = $2
		WHERE user_id = $1::uuid AND (last_step IS NULL OR last_step < $2)
	`, userID, step)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errReplay
	}
	return nil
}

func (r *repo) replaceTOTP(ctx context.Context, tx rowQuery, userID string, nonce, ciphertext []byte, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE admin_factors
		SET totp_ciphertext = $2, totp_nonce = $3, last_step = NULL, enrolled_at = $4
		WHERE user_id = $1::uuid
	`, userID, ciphertext, nonce, at)
	return err
}

func (r *repo) insertAdminChallenge(ctx context.Context, tx rowQuery, userID, purpose string, expires, created time.Time) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO admin_challenges (user_id, purpose, expires_at, created_at)
		VALUES ($1::uuid, $2, $3, $4)
		RETURNING id::text
	`, userID, purpose, expires, created).Scan(&id)
	return id, err
}

func (r *repo) consumeAdminChallenge(ctx context.Context, tx rowQuery, id string, at time.Time) (string, string, error) {
	var userID, purpose string
	err := tx.QueryRow(ctx, `
		UPDATE admin_challenges SET consumed_at = $2
		WHERE id = $1::uuid AND consumed_at IS NULL AND expires_at > $2
		RETURNING user_id::text, purpose
	`, id, at).Scan(&userID, &purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", platform.ErrUnauthenticated
	}
	return userID, purpose, err
}

func (r *repo) consumeRecovery(ctx context.Context, tx rowQuery, userID, hash string, at time.Time) error {
	tag, err := tx.Exec(ctx, `
		UPDATE recovery_codes SET used_at = $3
		WHERE user_id = $1::uuid AND code_hash = $2 AND used_at IS NULL
	`, userID, hash, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return platform.ErrUnauthenticated
	}
	return nil
}

func (r *repo) plaintextInAuthTables(ctx context.Context, code string) (bool, error) {
	var found bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM otp_challenges WHERE payload::text LIKE '%' || $1 || '%' OR code_hash = $1
			UNION ALL
			SELECT 1 FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%'
			UNION ALL
			SELECT 1 FROM recovery_codes WHERE code_hash = $1
		)
	`, code).Scan(&found)
	return found, err
}

func insertAudit(ctx context.Context, q rowQuery, actorID, companyID, action, entityType, entityID, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "auth"
	}
	_, err = q.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::jsonb)
	`, nullable(actorID), nullable(companyID), action, entityType, entityID, requestID, raw)
	return err
}

func nullable(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return platform.ErrConflict
	}
	return err
}

type rowQuery interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var errReplay = errors.New("totp replay")

// commitError persists the current transaction and then returns err to the caller.
type commitError struct{ err error }

func (e commitError) Error() string { return e.err.Error() }

func (e commitError) Unwrap() error { return e.err }
