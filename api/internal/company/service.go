package company

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/area"
	"varyaa/api/internal/auth"
	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

const maxActiveOffices = 3

var gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

// Service is company, team, office, billing, branding and file access.
type Service struct {
	pool    *pgxpool.Pool
	authn   *auth.Service
	files   files.Store
	areas   area.Policy
	maxByte int
}

func New(pool *pgxpool.Pool, authn *auth.Service, blobs files.Store, areas area.Policy, maxByte int) *Service {
	if maxByte <= 0 {
		maxByte = 2_000_000
	}
	if areas == nil {
		areas = area.Unconfigured{}
	}
	return &Service{pool: pool, authn: authn, files: blobs, areas: areas, maxByte: maxByte}
}

type Profile struct {
	ID           string `json:"id"`
	LegalName    string `json:"legalName"`
	DisplayName  string `json:"displayName"`
	Website      string `json:"website"`
	CompanySize  string `json:"companySize"`
	Greeting     string `json:"greeting"`
	CallerRole   string `json:"callerRole"`
	HR           Person `json:"hr"`
	LogoFileID   string `json:"logoFileId,omitempty"`
	LogoRevision int    `json:"logoRevision"`
}

type Person struct {
	UserID      string `json:"userId"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Designation string `json:"designation"`
}

type Member struct {
	ID     string `json:"id"`
	UserID string `json:"userId"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

type Office struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Line1        string `json:"line1"`
	Line2        string `json:"line2"`
	City         string `json:"city"`
	State        string `json:"state"`
	PIN          string `json:"pin"`
	ContactName  string `json:"contactName"`
	ContactPhone string `json:"contactPhone"`
	Default      bool   `json:"default"`
}

type Billing struct {
	LegalName string `json:"legalName"`
	Line1     string `json:"line1"`
	City      string `json:"city"`
	State     string `json:"state"`
	PIN       string `json:"pin"`
	GSTIN     string `json:"gstin,omitempty"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
}

func (s *Service) Profile(ctx context.Context, userID, companyID string) (Profile, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Profile{}, err
	}
	if err := require(role, "profile:read"); err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, s.pool, companyID, role, role != RoleViewer)
}

func (s *Service) UpdateProfile(ctx context.Context, userID, companyID, requestID string, legal, display, website, size string) (Profile, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Profile{}, err
	}
	if err := require(role, "profile:write"); err != nil {
		return Profile{}, err
	}
	legal = strings.TrimSpace(legal)
	display = strings.TrimSpace(display)
	if legal == "" {
		return Profile{}, &platform.ValidationError{Fields: map[string]string{"legalName": "Enter the legal company name."}}
	}
	if display == "" {
		display = legal
	}
	if website != "" && !strings.HasPrefix(website, "http://") && !strings.HasPrefix(website, "https://") {
		return Profile{}, &platform.ValidationError{Fields: map[string]string{"website": "Enter a valid website."}}
	}
	switch strings.TrimSpace(size) {
	case "", "under-10", "10-249", "250-999":
	default:
		return Profile{}, &platform.ValidationError{Fields: map[string]string{"companySize": "Choose a company size."}}
	}
	var previous string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT legal_name FROM companies WHERE id = $1::uuid`, companyID).Scan(&previous); err != nil {
			return mapErr(err)
		}
		_, err := tx.Exec(ctx, `
			UPDATE companies SET legal_name = $2, display_name = $3, website = $4, company_size = $5
			WHERE id = $1::uuid
		`, companyID, legal, display, strings.TrimSpace(website), strings.TrimSpace(size))
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, companyID, "company.profile", companyID, requestID, map[string]any{"previousLegalName": previous, "legalName": legal})
	})
	if err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, s.pool, companyID, role, true)
}

func (s *Service) Team(ctx context.Context, userID, companyID string) ([]Member, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return nil, err
	}
	if err := require(role, "team:read"); err != nil {
		return nil, err
	}
	return s.members(ctx, s.pool, companyID)
}

func (s *Service) AddTeammate(ctx context.Context, actor, companyID, email, memberRole, requestID, rawCookie string) (Member, string, error) {
	if err := s.fresh(ctx, rawCookie); err != nil {
		return Member{}, "", err
	}
	role, err := s.role(ctx, s.pool, actor, companyID)
	if err != nil {
		return Member{}, "", err
	}
	if err := require(role, "team:write"); err != nil {
		return Member{}, "", err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") {
		return Member{}, "", &platform.ValidationError{Fields: map[string]string{"email": "Enter a work email."}}
	}
	if memberRole != RoleHR && memberRole != RoleViewer && memberRole != RoleOwner {
		return Member{}, "", &platform.ValidationError{Fields: map[string]string{"role": "Choose a company role."}}
	}
	var member Member
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		userID, err := ensureUser(ctx, tx, email)
		if err != nil {
			return err
		}
		var existing, status string
		err = tx.QueryRow(ctx, `SELECT id::text, status FROM memberships WHERE company_id = $1::uuid AND user_id = $2::uuid`, companyID, userID).Scan(&existing, &status)
		if err == nil && status != "revoked" {
			return platform.ErrConflict
		}
		if err == nil && status == "revoked" {
			_, err = tx.Exec(ctx, `UPDATE memberships SET role = $2, status = 'pending' WHERE id = $1::uuid`, existing, memberRole)
		} else if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				INSERT INTO memberships (company_id, user_id, role, status) VALUES ($1::uuid, $2::uuid, $3, 'pending') RETURNING id::text
			`, companyID, userID, memberRole).Scan(&existing)
		}
		if err != nil {
			return mapErr(err)
		}
		member = Member{ID: existing, UserID: userID, Email: email, Role: memberRole, Status: "pending"}
		return audit(ctx, tx, actor, companyID, "team.add", existing, requestID, map[string]any{"role": memberRole})
	})
	return member, "/login/company?live=1", err
}

func (s *Service) ChangeRole(ctx context.Context, actor, companyID, membershipID, next, requestID, rawCookie string) error {
	if err := s.fresh(ctx, rawCookie); err != nil {
		return err
	}
	role, err := s.role(ctx, s.pool, actor, companyID)
	if err != nil {
		return err
	}
	if err := require(role, "team:write"); err != nil {
		return err
	}
	if next != RoleOwner && next != RoleHR && next != RoleViewer {
		return &platform.ValidationError{Fields: map[string]string{"role": "Choose a company role."}}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		var current, status string
		err := tx.QueryRow(ctx, `SELECT role, status FROM memberships WHERE id = $1::uuid AND company_id = $2::uuid`, membershipID, companyID).Scan(&current, &status)
		if err != nil {
			return mapErr(err)
		}
		if current == RoleOwner && next != RoleOwner {
			if err := ensureAnotherOwner(ctx, tx, companyID, membershipID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE memberships SET role = $2 WHERE id = $1::uuid`, membershipID, next)
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, companyID, "team.role", membershipID, requestID, map[string]any{"previousRole": current, "role": next, "status": status})
	})
}

func (s *Service) Deactivate(ctx context.Context, actor, companyID, membershipID, requestID, rawCookie string) error {
	if err := s.fresh(ctx, rawCookie); err != nil {
		return err
	}
	role, err := s.role(ctx, s.pool, actor, companyID)
	if err != nil {
		return err
	}
	if err := require(role, "team:write"); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		var current, status string
		err := tx.QueryRow(ctx, `SELECT role, status FROM memberships WHERE id = $1::uuid AND company_id = $2::uuid FOR UPDATE`, membershipID, companyID).Scan(&current, &status)
		if err != nil {
			return mapErr(err)
		}
		if status == "active" && current == RoleOwner {
			if err := ensureAnotherOwner(ctx, tx, companyID, membershipID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE memberships SET status = 'revoked' WHERE id = $1::uuid`, membershipID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, companyID, "team.deactivate", membershipID, requestID, map[string]any{"previousRole": current})
	})
}

func (s *Service) MakeOwner(ctx context.Context, actor, companyID, membershipID, requestID, rawCookie string) error {
	return s.ChangeRole(ctx, actor, companyID, membershipID, RoleOwner, requestID, rawCookie)
}

func (s *Service) Offices(ctx context.Context, userID, companyID string) ([]Office, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return nil, err
	}
	if err := require(role, "office:read"); err != nil {
		return nil, err
	}
	return s.offices(ctx, s.pool, companyID)
}

func (s *Service) AddOffice(ctx context.Context, userID, companyID, requestID string, office Office) (Office, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Office{}, err
	}
	if err := require(role, "office:write"); err != nil {
		return Office{}, err
	}
	if err := s.validOffice(&office); err != nil {
		return Office{}, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM company_offices WHERE company_id = $1::uuid AND active`, companyID).Scan(&count); err != nil {
			return err
		}
		if count >= maxActiveOffices {
			return ErrOfficeLimit
		}
		isDefault := count == 0 || office.Default
		if isDefault {
			if _, err := tx.Exec(ctx, `UPDATE company_offices SET is_default = false WHERE company_id = $1::uuid`, companyID); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO company_offices (company_id, label, line1, line2, city, state, pin, contact_name, contact_phone, is_default)
			VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text
		`, companyID, office.Label, office.Line1, office.Line2, office.City, office.State, office.PIN, office.ContactName, office.ContactPhone, isDefault).Scan(&office.ID)
		if err != nil {
			return err
		}
		office.Default = isDefault
		return audit(ctx, tx, userID, companyID, "office.add", office.ID, requestID, map[string]any{"label": office.Label})
	})
	return office, err
}

func (s *Service) UpdateOffice(ctx context.Context, userID, companyID, officeID, requestID string, office Office) (Office, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Office{}, err
	}
	if err := require(role, "office:write"); err != nil {
		return Office{}, err
	}
	if err := s.validOffice(&office); err != nil {
		return Office{}, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE company_offices SET label=$3, line1=$4, line2=$5, city=$6, state=$7, pin=$8, contact_name=$9, contact_phone=$10
			WHERE id=$1::uuid AND company_id=$2::uuid AND active
		`, officeID, companyID, office.Label, office.Line1, office.Line2, office.City, office.State, office.PIN, office.ContactName, office.ContactPhone)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		if office.Default {
			if _, err := tx.Exec(ctx, `UPDATE company_offices SET is_default = (id = $1::uuid) WHERE company_id = $2::uuid AND active`, officeID, companyID); err != nil {
				return err
			}
		}
		office.ID = officeID
		return audit(ctx, tx, userID, companyID, "office.update", officeID, requestID, map[string]any{"label": office.Label})
	})
	return office, err
}

func (s *Service) DeactivateOffice(ctx context.Context, userID, companyID, officeID, requestID string) error {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return err
	}
	if err := require(role, "office:write"); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE company_offices SET active = false, is_default = false WHERE id = $1::uuid AND company_id = $2::uuid`, officeID, companyID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		_, err = tx.Exec(ctx, `
			UPDATE company_offices SET is_default = true WHERE id = (
				SELECT id FROM company_offices WHERE company_id = $1::uuid AND active ORDER BY created_at LIMIT 1
			)
		`, companyID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, companyID, "office.deactivate", officeID, requestID, map[string]any{})
	})
}

func (s *Service) Billing(ctx context.Context, userID, companyID string) (Billing, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Billing{}, err
	}
	if err := require(role, "billing:read"); err != nil {
		return Billing{}, err
	}
	bill, err := s.billing(ctx, s.pool, companyID)
	if role == RoleViewer {
		bill.GSTIN = ""
	}
	return bill, err
}

func (s *Service) UpdateBilling(ctx context.Context, userID, companyID, requestID, rawCookie string, bill Billing) (Billing, error) {
	if err := s.fresh(ctx, rawCookie); err != nil {
		return Billing{}, err
	}
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return Billing{}, err
	}
	if err := require(role, "billing:write"); err != nil {
		return Billing{}, err
	}
	bill.GSTIN = strings.ToUpper(strings.TrimSpace(bill.GSTIN))
	if bill.GSTIN != "" && !gstinPattern.MatchString(bill.GSTIN) {
		return Billing{}, &platform.ValidationError{Fields: map[string]string{"gstin": "Enter a valid GSTIN."}}
	}
	if strings.TrimSpace(bill.LegalName) == "" {
		return Billing{}, &platform.ValidationError{Fields: map[string]string{"legalName": "Enter the billing name."}}
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE companies SET billing_legal_name=$2, billing_line1=$3, billing_city=$4, billing_state=$5,
				billing_pin=$6, gstin=$7, billing_phone=$8, billing_email=$9
			WHERE id=$1::uuid
		`, companyID, strings.TrimSpace(bill.LegalName), strings.TrimSpace(bill.Line1), strings.TrimSpace(bill.City), strings.TrimSpace(bill.State), strings.TrimSpace(bill.PIN), bill.GSTIN, strings.TrimSpace(bill.Phone), strings.TrimSpace(bill.Email))
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, companyID, "company.billing", companyID, requestID, map[string]any{"gstinChanged": bill.GSTIN != ""})
	})
	return bill, err
}

func (s *Service) UpdateGreeting(ctx context.Context, userID, companyID, greeting, requestID string) error {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return err
	}
	if err := require(role, "profile:write"); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE companies SET greeting = $2 WHERE id = $1::uuid`, companyID, strings.TrimSpace(greeting))
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, companyID, "company.greeting", companyID, requestID, map[string]any{})
	})
}

func (s *Service) SaveLogo(ctx context.Context, userID, companyID, requestID, declared string, body []byte) (string, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return "", err
	}
	if err := require(role, "profile:write"); err != nil {
		return "", err
	}
	if len(body) == 0 || len(body) > s.maxByte {
		return "", ErrFileSize
	}
	sniffed, ok := files.Sniff(body)
	if !ok {
		return "", ErrFileType
	}
	if declared != "" && !strings.EqualFold(strings.TrimSpace(strings.Split(declared, ";")[0]), sniffed) {
		return "", ErrFileMismatch
	}
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	if err := s.files.Put(ctx, key, body); err != nil {
		return "", err
	}
	var fileID string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO file_metadata (company_id, storage_key, content_type, byte_size, sha256, created_by)
			VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid) RETURNING id::text
		`, companyID, key, sniffed, len(body), sha256Hex(body), userID).Scan(&fileID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE companies SET logo_file_id = $2::uuid, logo_revision = logo_revision + 1, logo_placement_approved = false
			WHERE id = $1::uuid
		`, companyID, fileID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, userID, companyID, "company.logo", fileID, requestID, map[string]any{"contentType": sniffed})
	})
	if err != nil {
		_ = s.files.Delete(ctx, key)
		return "", err
	}
	return fileID, nil
}

func (s *Service) OpenFile(ctx context.Context, userID, companyID, fileID string) (string, []byte, error) {
	role, err := s.role(ctx, s.pool, userID, companyID)
	if err != nil {
		return "", nil, err
	}
	if err := require(role, "file:read"); err != nil {
		return "", nil, err
	}
	var key, content string
	err = s.pool.QueryRow(ctx, `
		SELECT storage_key, content_type FROM file_metadata WHERE id = $1::uuid AND company_id = $2::uuid
	`, fileID, companyID).Scan(&key, &content)
	if err != nil {
		return "", nil, mapErr(err)
	}
	body, err := s.files.Open(ctx, key)
	return content, body, err
}

func (s *Service) AdminCompany(ctx context.Context, adminID, companyID string) (Profile, []Member, error) {
	if err := s.mustAdmin(ctx, adminID); err != nil {
		return Profile{}, nil, err
	}
	profile, err := s.profile(ctx, s.pool, companyID, "platform_admin", true)
	if err != nil {
		return Profile{}, nil, err
	}
	members, err := s.members(ctx, s.pool, companyID)
	return profile, members, err
}

func (s *Service) AdminFind(ctx context.Context, adminID, query string) ([]Profile, error) {
	if err := s.mustAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	rows, err := s.pool.Query(ctx, `
		SELECT id::text FROM companies
		WHERE legal_name ILIKE '%' || $1 || '%' OR display_name ILIKE '%' || $1 || '%' OR id::text = $1
		ORDER BY legal_name LIMIT 20
	`, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Profile
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		profile, err := s.profile(ctx, s.pool, id, "platform_admin", true)
		if err != nil {
			return nil, err
		}
		out = append(out, profile)
	}
	if out == nil {
		out = []Profile{}
	}
	return out, rows.Err()
}

func (s *Service) AdminHRContact(ctx context.Context, adminID, companyID, userID, phone, designation, requestID string) error {
	if err := s.mustAdmin(ctx, adminID); err != nil {
		return err
	}
	if strings.TrimSpace(requestID) == "" {
		requestID = "admin"
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		var member string
		err := tx.QueryRow(ctx, `SELECT id::text FROM memberships WHERE company_id=$1::uuid AND user_id=$2::uuid AND status <> 'revoked'`, companyID, userID).Scan(&member)
		if err != nil {
			return mapErr(err)
		}
		_, err = tx.Exec(ctx, `UPDATE users SET phone=$2, designation=$3 WHERE id=$1::uuid`, userID, strings.TrimSpace(phone), strings.TrimSpace(designation))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE companies SET hr_user_id=$2::uuid WHERE id=$1::uuid`, companyID, userID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, adminID, companyID, "admin.hr_contact", member, requestID, map[string]any{"userId": userID})
	})
}

func (s *Service) AdminRecover(ctx context.Context, adminID, companyID, membershipID, reason, requestID string) error {
	if err := s.mustAdmin(ctx, adminID); err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return &platform.ValidationError{Fields: map[string]string{"reason": "Record why ownership is being restored."}}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		var previous, status, userID string
		err := tx.QueryRow(ctx, `SELECT role, status, user_id::text FROM memberships WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, membershipID, companyID).Scan(&previous, &status, &userID)
		if err != nil {
			return mapErr(err)
		}
		nextStatus := status
		if status == "revoked" {
			nextStatus = "active"
		}
		_, err = tx.Exec(ctx, `UPDATE memberships SET role='owner', status=$2 WHERE id=$1::uuid`, membershipID, nextStatus)
		if err != nil {
			return err
		}
		return audit(ctx, tx, adminID, companyID, "admin.owner_recovery", membershipID, requestID, map[string]any{
			"previousRole": previous, "role": RoleOwner, "previousStatus": status, "status": nextStatus, "reason": reason, "userId": userID,
		})
	})
}

func (s *Service) fresh(ctx context.Context, raw string) error {
	if s.authn == nil {
		return platform.ErrUnauthenticated
	}
	return s.authn.RequireFresh(ctx, raw)
}

func (s *Service) mustAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id=$1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}

func (s *Service) role(ctx context.Context, q rowQuery, userID, companyID string) (string, error) {
	var role, status string
	err := q.QueryRow(ctx, `SELECT role, status FROM memberships WHERE company_id=$1::uuid AND user_id=$2::uuid`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && status != "active" {
		return "", platform.ErrNotFound
	}
	return role, err
}

func (s *Service) validOffice(office *Office) error {
	office.Label = strings.TrimSpace(office.Label)
	office.Line1 = strings.TrimSpace(office.Line1)
	office.City = strings.TrimSpace(office.City)
	office.State = strings.TrimSpace(office.State)
	office.PIN = strings.TrimSpace(office.PIN)
	fields := map[string]string{}
	if office.Label == "" || office.Line1 == "" || office.City == "" || office.State == "" {
		fields["address"] = "Enter the office label, street, city and state."
	}
	if len(office.PIN) != 6 {
		fields["pin"] = "Enter a 6-digit PIN code."
	}
	if len(fields) > 0 {
		return &platform.ValidationError{Fields: fields}
	}
	ok, err := s.areas.Allows(office.PIN)
	if errors.Is(err, area.ErrUnconfigured) {
		return ErrAreaUnconfigured
	}
	if err != nil {
		return err
	}
	if !ok {
		return &platform.ValidationError{Fields: map[string]string{"pin": "Sorry, we don't deliver to this PIN code yet. Please contact Varyaa."}}
	}
	return nil
}

func (s *Service) profile(ctx context.Context, q rowQuery, companyID, caller string, _ bool) (Profile, error) {
	var profile Profile
	var hrID *string
	err := q.QueryRow(ctx, `
		SELECT id::text, legal_name, display_name, website, company_size, greeting, hr_user_id::text, COALESCE(logo_file_id::text, ''), logo_revision
		FROM companies WHERE id=$1::uuid
	`, companyID).Scan(&profile.ID, &profile.LegalName, &profile.DisplayName, &profile.Website, &profile.CompanySize, &profile.Greeting, &hrID, &profile.LogoFileID, &profile.LogoRevision)
	if err != nil {
		return Profile{}, mapErr(err)
	}
	if strings.TrimSpace(profile.DisplayName) == "" {
		profile.DisplayName = profile.LegalName
	}
	profile.CallerRole = caller
	if hrID != nil {
		_ = q.QueryRow(ctx, `SELECT id::text, display_name, email, phone, designation FROM users WHERE id=$1::uuid`, *hrID).
			Scan(&profile.HR.UserID, &profile.HR.Name, &profile.HR.Email, &profile.HR.Phone, &profile.HR.Designation)
	}
	return profile, nil
}

func (s *Service) members(ctx context.Context, q rowQuery, companyID string) ([]Member, error) {
	rows, err := q.Query(ctx, `
		SELECT m.id::text, u.id::text, u.email, u.display_name, m.role, m.status
		FROM memberships m JOIN users u ON u.id = m.user_id
		WHERE m.company_id=$1::uuid AND m.status <> 'revoked'
		ORDER BY u.email
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var member Member
		if err := rows.Scan(&member.ID, &member.UserID, &member.Email, &member.Name, &member.Role, &member.Status); err != nil {
			return nil, err
		}
		out = append(out, member)
	}
	if out == nil {
		out = []Member{}
	}
	return out, rows.Err()
}

func (s *Service) offices(ctx context.Context, q rowQuery, companyID string) ([]Office, error) {
	rows, err := q.Query(ctx, `
		SELECT id::text, label, line1, line2, city, state, pin, contact_name, contact_phone, is_default
		FROM company_offices WHERE company_id=$1::uuid AND active ORDER BY is_default DESC, label
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Office
	for rows.Next() {
		var office Office
		if err := rows.Scan(&office.ID, &office.Label, &office.Line1, &office.Line2, &office.City, &office.State, &office.PIN, &office.ContactName, &office.ContactPhone, &office.Default); err != nil {
			return nil, err
		}
		out = append(out, office)
	}
	if out == nil {
		out = []Office{}
	}
	return out, rows.Err()
}

func (s *Service) billing(ctx context.Context, q rowQuery, companyID string) (Billing, error) {
	var bill Billing
	err := q.QueryRow(ctx, `
		SELECT billing_legal_name, billing_line1, billing_city, billing_state, billing_pin, gstin, billing_phone, billing_email
		FROM companies WHERE id=$1::uuid
	`, companyID).Scan(&bill.LegalName, &bill.Line1, &bill.City, &bill.State, &bill.PIN, &bill.GSTIN, &bill.Phone, &bill.Email)
	return bill, mapErr(err)
}

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func lockCompany(ctx context.Context, tx pgx.Tx, companyID string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM companies WHERE id=$1::uuid FOR UPDATE`, companyID).Scan(&id)
	return mapErr(err)
}

func ensureAnotherOwner(ctx context.Context, tx pgx.Tx, companyID, except string) error {
	var owners int
	err := tx.QueryRow(ctx, `
		SELECT count(*) FROM memberships
		WHERE company_id=$1::uuid AND role='owner' AND status='active' AND id <> $2::uuid
	`, companyID, except).Scan(&owners)
	if err != nil {
		return err
	}
	if owners < 1 {
		return ErrLastOwner
	}
	return nil
}

func ensureUser(ctx context.Context, tx pgx.Tx, email string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM users WHERE email_normalized=$1`, email).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	name := strings.Split(email, "@")[0]
	err = tx.QueryRow(ctx, `INSERT INTO users (email, display_name, platform_role) VALUES ($1, $2, 'none') RETURNING id::text`, email, name).Scan(&id)
	return id, mapErr(err)
}

func audit(ctx context.Context, tx pgx.Tx, actor, companyID, action, entity, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "company"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, 'company', $4, $5, $6::jsonb)
	`, actor, companyID, action, entity, requestID, raw)
	return err
}

func randomKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return platform.ErrConflict
	}
	return err
}

var (
	ErrOfficeLimit      = officeLimit{}
	ErrLastOwner        = lastOwner{}
	ErrFileType         = fileType{}
	ErrFileMismatch     = fileMismatch{}
	ErrFileSize         = fileSize{}
	ErrAreaUnconfigured = areaUnset{}
)

type officeLimit struct{}

func (officeLimit) Error() string { return "office limit" }

type lastOwner struct{}

func (lastOwner) Error() string { return "last owner" }

type fileType struct{}

func (fileType) Error() string { return "file type" }

type fileMismatch struct{}

func (fileMismatch) Error() string { return "file mismatch" }

type fileSize struct{}

func (fileSize) Error() string { return "file size" }

type areaUnset struct{}

func (areaUnset) Error() string { return "service area is not configured" }
