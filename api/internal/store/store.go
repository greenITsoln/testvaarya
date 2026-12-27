package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/platform"
)

// Querier is the subset of pgx used inside a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store is the PostgreSQL repository. Company-scoped reads require a company id.
type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

type User struct {
	ID           string
	Email        string
	DisplayName  string
	PlatformRole string
}

type Company struct {
	ID          string
	LegalName   string
	DisplayName string
}

type CompanyChange struct {
	ActorUserID string
	LegalName   string
	DisplayName string
	RequestID   string
	Metadata    map[string]any
}

type FileChange struct {
	CompanyID   string
	StorageKey  string
	ContentType string
	ByteSize    int64
	SHA256      string
	CreatedBy   string
	RequestID   string
}

type FileMeta struct {
	ID         string
	CompanyID  string
	StorageKey string
}

// WithTx commits when fn returns nil and rolls back otherwise.
func (s *Store) WithTx(ctx context.Context, fn func(context.Context, Querier) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(ctx)
		}
	}()
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	committed = true
	return nil
}

func (s *Store) InsertUser(ctx context.Context, email, displayName, platformRole string) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (email, display_name, platform_role)
		VALUES ($1, $2, $3)
		RETURNING id::text, email, display_name, platform_role
	`, email, displayName, platformRole).Scan(&user.ID, &user.Email, &user.DisplayName, &user.PlatformRole)
	return user, mapErr(err)
}

func (s *Store) FindUserByEmail(ctx context.Context, email string) (User, error) {
	var user User
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, email, display_name, platform_role
		FROM users
		WHERE email_normalized = lower(btrim($1))
	`, email).Scan(&user.ID, &user.Email, &user.DisplayName, &user.PlatformRole)
	return user, mapErr(err)
}

func (s *Store) InsertMembership(ctx context.Context, companyID, userID, role string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO memberships (company_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3)
	`, companyID, userID, role)
	return mapErr(err)
}

func (s *Store) ListMembershipUserIDs(ctx context.Context, companyID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT user_id::text FROM memberships
		WHERE company_id = $1::uuid AND status = 'active'
		ORDER BY user_id
	`, companyID)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) ListAllCompanies(ctx context.Context) ([]Company, error) {
	return s.queryCompanies(ctx, `
		SELECT id::text, legal_name, display_name
		FROM companies
		ORDER BY legal_name, id
	`)
}

func (s *Store) ListCompaniesForUser(ctx context.Context, userID string) ([]Company, error) {
	return s.queryCompanies(ctx, `
		SELECT c.id::text, c.legal_name, c.display_name
		FROM companies c
		JOIN memberships m ON m.company_id = c.id
		WHERE m.user_id = $1::uuid AND m.status = 'active'
		ORDER BY c.legal_name, c.id
	`, userID)
}

func (s *Store) queryCompanies(ctx context.Context, sql string, args ...any) ([]Company, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	var out []Company
	for rows.Next() {
		var company Company
		if err := rows.Scan(&company.ID, &company.LegalName, &company.DisplayName); err != nil {
			return nil, err
		}
		out = append(out, company)
	}
	if out == nil {
		out = []Company{}
	}
	return out, rows.Err()
}

// RecordCompany writes the company, audit row, and outbox event in one transaction.
func (s *Store) RecordCompany(ctx context.Context, change CompanyChange) (Company, error) {
	var company Company
	err := s.WithTx(ctx, func(ctx context.Context, q Querier) error {
		err := q.QueryRow(ctx, `
			INSERT INTO companies (legal_name, display_name)
			VALUES ($1, $2)
			RETURNING id::text, legal_name, display_name
		`, change.LegalName, change.DisplayName).Scan(&company.ID, &company.LegalName, &company.DisplayName)
		if err != nil {
			return mapErr(err)
		}
		if err := insertAudit(ctx, q, change.ActorUserID, company.ID, "company.create", "company", company.ID, change.RequestID, change.Metadata); err != nil {
			return err
		}
		return insertOutbox(ctx, q, company.ID, "company.created", map[string]any{"companyId": company.ID})
	})
	return company, err
}

// RecordFile writes tenant-scoped file metadata, audit, and outbox in one transaction.
func (s *Store) RecordFile(ctx context.Context, change FileChange) (FileMeta, error) {
	var file FileMeta
	err := s.WithTx(ctx, func(ctx context.Context, q Querier) error {
		err := q.QueryRow(ctx, `
			INSERT INTO file_metadata (company_id, storage_key, content_type, byte_size, sha256, created_by)
			VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid)
			RETURNING id::text, company_id::text, storage_key
		`, change.CompanyID, change.StorageKey, change.ContentType, change.ByteSize, change.SHA256, nullable(change.CreatedBy)).Scan(&file.ID, &file.CompanyID, &file.StorageKey)
		if err != nil {
			return mapErr(err)
		}
		if err := insertAudit(ctx, q, change.CreatedBy, change.CompanyID, "file.record", "file_metadata", file.ID, change.RequestID, map[string]any{"storageKey": change.StorageKey}); err != nil {
			return err
		}
		return insertOutbox(ctx, q, change.CompanyID, "file.recorded", map[string]any{"fileId": file.ID, "companyId": change.CompanyID})
	})
	return file, err
}

// GetFile returns a file only when it belongs to companyID.
func (s *Store) GetFile(ctx context.Context, companyID, fileID string) (FileMeta, error) {
	var file FileMeta
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, company_id::text, storage_key
		FROM file_metadata
		WHERE company_id = $1::uuid AND id = $2::uuid
	`, companyID, fileID).Scan(&file.ID, &file.CompanyID, &file.StorageKey)
	return file, mapErr(err)
}

func insertAudit(ctx context.Context, q Querier, actorID, companyID, action, entityType, entityID, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7::jsonb)
	`, nullable(actorID), nullable(companyID), action, entityType, entityID, requestID, raw)
	return mapErr(err)
}

func insertOutbox(ctx context.Context, q Querier, companyID, eventType string, payload map[string]any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `
		INSERT INTO outbox (company_id, event_type, payload) VALUES ($1::uuid, $2, $3::jsonb)
	`, nullable(companyID), eventType, raw)
	return mapErr(err)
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
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return platform.ErrConflict
		case "23503", "23514", "22P02":
			return platform.ErrInvalid
		default:
			return err
		}
	}
	return err
}
