package recipient

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/area"
	"varyaa/api/internal/platform"
)

// Service is the company recipient directory and employee import workflow.
type Service struct {
	pool   *pgxpool.Pool
	areas  area.Policy
	limits Limits
	now    func() time.Time
}

func New(pool *pgxpool.Pool, areas area.Policy, limits Limits) *Service {
	if areas == nil {
		areas = area.Unconfigured{}
	}
	return &Service{pool: pool, areas: areas, limits: limits.normalized(), now: func() time.Time { return time.Now().UTC() }}
}

func (s *Service) List(ctx context.Context, userID, companyID string, query ListQuery) (Page, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return Page{}, err
	}
	page, size := normalizePage(query)
	where := []string{"r.company_id = $1::uuid"}
	args := []any{companyID}
	if text := strings.TrimSpace(query.Q); text != "" {
		args = append(args, "%"+escapeLike(text)+"%")
		n := len(args)
		where = append(where, "(r.name ILIKE $"+itoa(n)+" OR r.email_normalized ILIKE $"+itoa(n)+" OR COALESCE(r.employee_id, '') ILIKE $"+itoa(n)+" OR r.phone ILIKE $"+itoa(n)+" OR r.internal_ref ILIKE $"+itoa(n)+")")
	}
	switch query.Status {
	case "", "all":
	case "active":
		where = append(where, "r.active")
	case "inactive":
		where = append(where, "NOT r.active")
	default:
		return Page{}, &platform.ValidationError{Fields: map[string]string{"status": "Filter by active, inactive, or all."}}
	}
	if group := strings.TrimSpace(query.BudgetGroup); group != "" {
		args = append(args, strings.ToLower(group))
		where = append(where, "r.budget_group_normalized = $"+itoa(len(args)))
	}
	if department := strings.TrimSpace(query.Department); department != "" {
		args = append(args, strings.ToLower(department))
		where = append(where, "lower(r.department) = $"+itoa(len(args)))
	}
	if band := strings.TrimSpace(query.BandID); band != "" {
		args = append(args, band)
		where = append(where, "r.band_id = $"+itoa(len(args))+"::uuid")
	}
	filter := strings.Join(where, " AND ")
	var filtered int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM recipients r WHERE "+filter, args...).Scan(&filtered); err != nil {
		return Page{}, err
	}
	var total, active, inactive int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE active), count(*) FILTER (WHERE NOT active)
		FROM recipients WHERE company_id = $1::uuid
	`, companyID).Scan(&total, &active, &inactive); err != nil {
		return Page{}, err
	}
	order := sortSQL(query.Sort, query.Order)
	args = append(args, size, (page-1)*size)
	rows, err := s.pool.Query(ctx, `
		SELECT r.id::text, r.internal_ref, COALESCE(r.employee_id, ''), r.name, r.email, r.phone,
		       r.budget_group, r.department, r.active, COALESCE(r.band_id::text, ''), COALESCE(b.label, ''),
		       COALESCE(b.amount_paise, 0), r.address_line_1, r.address_line_2, r.city, r.state, r.pin,
		       r.created_at, r.updated_at
		FROM recipients r
		LEFT JOIN budget_bands b ON b.id = r.band_id
		WHERE `+filter+`
		ORDER BY `+order+`
		LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	items := []Recipient{}
	for rows.Next() {
		item, err := scanRecipient(rows)
		if err != nil {
			return Page{}, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	return Page{Items: items, Page: page, PageSize: size, FilteredTotal: filtered, Total: total, ActiveCount: active, InactiveCount: inactive}, nil
}

func (s *Service) Get(ctx context.Context, userID, companyID, recipientID string) (Recipient, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return Recipient{}, err
	}
	return s.one(ctx, s.pool, companyID, recipientID)
}

func (s *Service) Create(ctx context.Context, userID, companyID, requestID string, in Input) (Recipient, error) {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return Recipient{}, err
	}
	row, err := s.prepareManual(ctx, companyID, "", in)
	if err != nil {
		return Recipient{}, err
	}
	var id string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		if err := s.ensureUnique(ctx, tx, companyID, "", row); err != nil {
			return err
		}
		ref, err := s.insertRow(ctx, tx, companyID, row)
		if err != nil {
			return err
		}
		id = ref.id
		return s.audit(ctx, tx, userID, companyID, "recipient.create", id, requestID, map[string]any{"recipientId": id, "budgetGroup": row.BudgetGroup})
	})
	if err != nil {
		return Recipient{}, err
	}
	return s.one(ctx, s.pool, companyID, id)
}

func (s *Service) Update(ctx context.Context, userID, companyID, recipientID, requestID string, in Input) (Recipient, error) {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return Recipient{}, err
	}
	row, err := s.prepareManual(ctx, companyID, recipientID, in)
	if err != nil {
		return Recipient{}, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		if _, err := s.one(ctx, tx, companyID, recipientID); err != nil {
			return err
		}
		if err := s.ensureUnique(ctx, tx, companyID, recipientID, row); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE recipients SET
				employee_id = NULLIF($3, ''),
				name = $4,
				email = $5,
				email_normalized = $6,
				phone = $7,
				budget_group = $8,
				budget_group_normalized = $9,
				department = $10,
				band_id = NULLIF($11, '')::uuid,
				address_line_1 = $12,
				address_line_2 = $13,
				city = $14,
				state = $15,
				pin = $16
			WHERE company_id = $1::uuid AND id = $2::uuid
		`, companyID, recipientID, row.EmployeeID, row.Name, row.Email, strings.ToLower(row.Email), row.Phone, row.BudgetGroup, strings.ToLower(row.BudgetGroup), row.Department, row.BandID, row.AddressLine1, row.AddressLine2, row.City, row.State, row.PIN)
		if err != nil {
			return mapErr(err)
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		return s.audit(ctx, tx, userID, companyID, "recipient.update", recipientID, requestID, map[string]any{"recipientId": recipientID, "fields": "profile"})
	})
	if err != nil {
		return Recipient{}, err
	}
	return s.one(ctx, s.pool, companyID, recipientID)
}

func (s *Service) SetActive(ctx context.Context, userID, companyID, recipientID, requestID string, active bool) (Recipient, error) {
	if err := s.authorize(ctx, userID, companyID, actionWrite); err != nil {
		return Recipient{}, err
	}
	action := "recipient.deactivate"
	if active {
		action = "recipient.activate"
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := lockCompany(ctx, tx, companyID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE recipients SET active = $3 WHERE company_id = $1::uuid AND id = $2::uuid`, companyID, recipientID, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		return s.audit(ctx, tx, userID, companyID, action, recipientID, requestID, map[string]any{"recipientId": recipientID, "active": active})
	})
	if err != nil {
		return Recipient{}, err
	}
	return s.one(ctx, s.pool, companyID, recipientID)
}

func (s *Service) Options(ctx context.Context, userID, companyID string) (Options, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return Options{}, err
	}
	groups, err := s.strings(ctx, `SELECT DISTINCT budget_group FROM recipients WHERE company_id = $1::uuid AND btrim(budget_group) <> '' ORDER BY budget_group`, companyID)
	if err != nil {
		return Options{}, err
	}
	departments, err := s.strings(ctx, `SELECT DISTINCT department FROM recipients WHERE company_id = $1::uuid AND btrim(department) <> '' ORDER BY department`, companyID)
	if err != nil {
		return Options{}, err
	}
	bands, err := s.activeBands(ctx)
	if err != nil {
		return Options{}, err
	}
	options := make([]BandOption, 0, len(bands))
	for _, band := range bands {
		options = append(options, BandOption{ID: band.ID, Label: band.Label, AmountPaise: band.AmountPaise})
	}
	if groups == nil {
		groups = []string{}
	}
	if departments == nil {
		departments = []string{}
	}
	return Options{BudgetGroups: groups, Departments: departments, Bands: options}, nil
}

func (s *Service) Template(ctx context.Context, userID, companyID, kind string) ([]byte, error) {
	if err := s.authorize(ctx, userID, companyID, actionRead); err != nil {
		return nil, err
	}
	switch kind {
	case "csv":
		return TemplateCSV()
	case "xlsx":
		return TemplateXLSX()
	default:
		return nil, platform.ErrInvalid
	}
}

func (s *Service) Export(ctx context.Context, userID, companyID, requestID string) ([]byte, error) {
	if err := s.authorize(ctx, userID, companyID, actionExport); err != nil {
		return nil, err
	}
	return s.exportCompany(ctx, userID, companyID, requestID, false)
}

func (s *Service) AdminExport(ctx context.Context, adminID, companyID, requestID string) ([]byte, error) {
	if err := s.mustAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	if err := s.companyExists(ctx, companyID); err != nil {
		return nil, err
	}
	return s.exportCompany(ctx, adminID, companyID, requestID, true)
}

func (s *Service) exportCompany(ctx context.Context, actor, companyID, requestID string, admin bool) ([]byte, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT name, email, phone FROM recipients WHERE company_id = $1::uuid ORDER BY lower(name), id
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	people := []Recipient{}
	for rows.Next() {
		var person Recipient
		if err := rows.Scan(&person.Name, &person.Email, &person.Phone); err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	body, err := EmployeeCSV(people)
	if err != nil {
		return nil, err
	}
	action := "recipient.export"
	if admin {
		action = "recipient.admin_export"
	}
	if err := s.tx(ctx, func(tx pgx.Tx) error {
		return s.audit(ctx, tx, actor, companyID, action, companyID, requestID, map[string]any{"count": len(people), "columns": "name,email,phone"})
	}); err != nil {
		return nil, err
	}
	return body, nil
}

type inserted struct {
	id string
}

func (s *Service) prepareManual(ctx context.Context, companyID, except string, in Input) (PreviewRow, error) {
	raw := Raw{
		SourceRow: 1, EmployeeID: in.EmployeeID, Name: in.Name, Email: in.Email, Phone: in.Phone,
		BudgetGroup: in.BudgetGroup, Department: in.Department, Band: in.Band,
		AddressLine1: in.AddressLine1, AddressLine2: in.AddressLine2, City: in.City, State: in.State, PIN: in.PIN,
	}
	if in.Active == nil {
		raw.Active = "yes"
	} else if *in.Active {
		raw.Active = "yes"
	} else {
		raw.Active = "no"
	}
	if strings.TrimSpace(in.BandID) != "" {
		raw.Band = strings.TrimSpace(in.BandID)
	}
	bands, err := s.activeBands(ctx)
	if err != nil {
		return PreviewRow{}, err
	}
	emails, employees, err := s.known(ctx, s.pool, companyID, except)
	if err != nil {
		return PreviewRow{}, err
	}
	rows, err := Classify([]Raw{raw}, bands, emails, employees, s.allow)
	if err != nil {
		return PreviewRow{}, err
	}
	if len(rows) != 1 {
		return PreviewRow{}, &platform.ValidationError{Fields: map[string]string{"name": "Name is required."}}
	}
	row := rows[0]
	if row.Status != statusValid {
		return PreviewRow{}, issuesError(row.Issues)
	}
	return row, nil
}

func (s *Service) allow(pin string) (bool, error) {
	ok, err := s.areas.Allows(pin)
	if errors.Is(err, area.ErrUnconfigured) {
		return false, ErrPINUnconfigured
	}
	return ok, err
}

func (s *Service) ensureUnique(ctx context.Context, tx pgx.Tx, companyID, except string, row PreviewRow) error {
	var emailID, employeeID string
	var emailActive, employeeActive bool
	err := tx.QueryRow(ctx, `
		SELECT id::text, active FROM recipients
		WHERE company_id = $1::uuid AND email_normalized = $2 AND id <> COALESCE(NULLIF($3, '')::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
	`, companyID, strings.ToLower(row.Email), except).Scan(&emailID, &emailActive)
	if err == nil {
		suggestion := "Edit the existing recipient instead of adding a second record."
		if !emailActive {
			suggestion = "This recipient is deactivated. Edit or reactivate the existing record."
		}
		return &platform.ValidationError{Fields: map[string]string{"email": "Email already exists. " + suggestion}}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if row.EmployeeID == "" {
		return nil
	}
	err = tx.QueryRow(ctx, `
		SELECT id::text, active FROM recipients
		WHERE company_id = $1::uuid AND lower(employee_id) = lower($2)
		  AND id <> COALESCE(NULLIF($3, '')::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
	`, companyID, row.EmployeeID, except).Scan(&employeeID, &employeeActive)
	if err == nil {
		suggestion := "Edit the existing recipient instead of adding a second record."
		if !employeeActive {
			suggestion = "This employee ID belongs to a deactivated recipient. Edit or reactivate that record."
		}
		return &platform.ValidationError{Fields: map[string]string{"employeeId": "Duplicate employee ID. " + suggestion}}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	return nil
}

func (s *Service) insertRow(ctx context.Context, tx pgx.Tx, companyID string, row PreviewRow) (inserted, error) {
	var last error
	for attempt := 0; attempt < 5; attempt++ {
		ref, err := newRef()
		if err != nil {
			return inserted{}, err
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO recipients (
				company_id, employee_id, internal_ref, name, email, email_normalized, phone,
				budget_group, budget_group_normalized, department, active, band_id,
				address_line_1, address_line_2, city, state, pin
			) VALUES (
				$1::uuid, NULLIF($2, ''), $3, $4, $5, $6, $7,
				$8, $9, $10, $11, NULLIF($12, '')::uuid,
				$13, $14, $15, $16, $17
			) RETURNING id::text
		`, companyID, row.EmployeeID, ref, row.Name, row.Email, strings.ToLower(row.Email), row.Phone,
			row.BudgetGroup, strings.ToLower(row.BudgetGroup), row.Department, row.Active, row.BandID,
			row.AddressLine1, row.AddressLine2, row.City, row.State, row.PIN).Scan(&id)
		if err == nil {
			return inserted{id: id}, nil
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "ref") {
			last = err
			continue
		}
		return inserted{}, mapErr(err)
	}
	return inserted{}, last
}

func newRef() (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "R" + strings.ToUpper(hex.EncodeToString(buf)), nil
}

func (s *Service) known(ctx context.Context, q rowQuery, companyID, except string) (map[string]bool, map[string]bool, error) {
	rows, err := q.Query(ctx, `
		SELECT email_normalized, COALESCE(lower(employee_id), ''), active
		FROM recipients WHERE company_id = $1::uuid AND id <> COALESCE(NULLIF($2, '')::uuid, '00000000-0000-0000-0000-000000000000'::uuid)
	`, companyID, except)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	emails := map[string]bool{}
	employees := map[string]bool{}
	for rows.Next() {
		var email, employee string
		var active bool
		if err := rows.Scan(&email, &employee, &active); err != nil {
			return nil, nil, err
		}
		emails[email] = active
		if employee != "" {
			employees[employee] = active
		}
	}
	return emails, employees, rows.Err()
}

func (s *Service) activeBands(ctx context.Context) ([]bandRef, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, label, amount_paise FROM budget_bands WHERE active ORDER BY amount_paise, label`)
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

func (s *Service) strings(ctx context.Context, sql, companyID string) ([]string, error) {
	rows, err := s.pool.Query(ctx, sql, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		out = append(out, value)
	}
	return out, rows.Err()
}

func (s *Service) one(ctx context.Context, q rowQuery, companyID, recipientID string) (Recipient, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id::text, r.internal_ref, COALESCE(r.employee_id, ''), r.name, r.email, r.phone,
		       r.budget_group, r.department, r.active, COALESCE(r.band_id::text, ''), COALESCE(b.label, ''),
		       COALESCE(b.amount_paise, 0), r.address_line_1, r.address_line_2, r.city, r.state, r.pin,
		       r.created_at, r.updated_at
		FROM recipients r
		LEFT JOIN budget_bands b ON b.id = r.band_id
		WHERE r.company_id = $1::uuid AND r.id = $2::uuid
	`, companyID, recipientID)
	if err != nil {
		return Recipient{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Recipient{}, err
		}
		return Recipient{}, platform.ErrNotFound
	}
	return scanRecipient(rows)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRecipient(row scanner) (Recipient, error) {
	var item Recipient
	err := row.Scan(
		&item.ID, &item.InternalRef, &item.EmployeeID, &item.Name, &item.Email, &item.Phone,
		&item.BudgetGroup, &item.Department, &item.Active, &item.BandID, &item.BandLabel, &item.AmountPaise,
		&item.AddressLine1, &item.AddressLine2, &item.City, &item.State, &item.PIN, &item.CreatedAt, &item.UpdatedAt,
	)
	return item, err
}

func (s *Service) authorize(ctx context.Context, userID, companyID, action string) error {
	var role, status string
	err := s.pool.QueryRow(ctx, `SELECT role, status FROM memberships WHERE company_id = $1::uuid AND user_id = $2::uuid`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	if !allow(role, action) {
		return platform.ErrForbidden
	}
	return nil
}

func allow(role, action string) bool {
	switch role {
	case "owner":
		return action == actionRead || action == actionWrite || action == actionExport
	case "hr_manager":
		return action == actionRead || action == actionWrite || action == actionExport
	case "viewer":
		return action == actionRead
	case "recipient", "finance_payer":
		return false
	default:
		return false
	}
}

func (s *Service) mustAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id = $1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}

func (s *Service) companyExists(ctx context.Context, companyID string) error {
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id::text FROM companies WHERE id = $1::uuid`, companyID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	return err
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
	err := tx.QueryRow(ctx, `SELECT id::text FROM companies WHERE id = $1::uuid FOR UPDATE`, companyID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return platform.ErrNotFound
	}
	return err
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, actor, companyID, action, entity, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "recipient"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, 'recipient', $4, $5, $6::jsonb)
	`, actor, companyID, action, entity, requestID, raw)
	return err
}

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func issuesError(issues []Issue) error {
	fields := map[string]string{}
	for _, issue := range issues {
		if _, ok := fields[issue.Field]; ok {
			continue
		}
		message := issue.Message
		if issue.Suggestion != "" {
			message += " " + issue.Suggestion
		}
		fields[issue.Field] = message
	}
	if len(fields) == 0 {
		fields["recipient"] = "Check the submitted fields."
	}
	return &platform.ValidationError{Fields: fields}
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

func normalizePage(query ListQuery) (int, int) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	size := query.PageSize
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return page, size
}

func sortSQL(sort, order string) string {
	column := "lower(r.name)"
	switch sort {
	case "", "name":
		column = "lower(r.name)"
	case "email":
		column = "r.email_normalized"
	case "employeeId":
		column = "lower(COALESCE(r.employee_id, ''))"
	case "budgetGroup":
		column = "r.budget_group_normalized"
	case "department":
		column = "lower(r.department)"
	case "active":
		column = "r.active"
	case "createdAt":
		column = "r.created_at"
	default:
		column = "lower(r.name)"
	}
	direction := "ASC"
	if strings.EqualFold(order, "desc") {
		direction = "DESC"
	}
	return column + " " + direction + ", r.id ASC"
}

func escapeLike(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "%", "\\%")
	value = strings.ReplaceAll(value, "_", "\\_")
	return value
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
