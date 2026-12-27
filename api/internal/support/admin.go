package support

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

func (s *Service) AdminList(ctx context.Context, adminID string, q AdminListQuery) (AdminIssuePage, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AdminIssuePage{}, err
	}
	page, pageSize := pageBounds(q.Page, q.PageSize)
	where := []string{"TRUE"}
	args := []any{}
	next := 1
	add := func(clause string, value any) {
		where = append(where, fmt.Sprintf(clause, next))
		args = append(args, value)
		next++
	}
	if term := strings.TrimSpace(q.Q); term != "" {
		where = append(where, fmt.Sprintf(`(i.reference ILIKE '%%' || $%d || '%%' ESCAPE '\' OR i.message ILIKE '%%' || $%d || '%%' ESCAPE '\' OR i.contact_email ILIKE '%%' || $%d || '%%' ESCAPE '\' OR COALESCE(c.public_ref,'') ILIKE '%%' || $%d || '%%' ESCAPE '\' OR COALESCE(go.reference,'') ILIKE '%%' || $%d || '%%' ESCAPE '\' OR COALESCE(co.display_name,'') ILIKE '%%' || $%d || '%%' ESCAPE '\')`, next, next+1, next+2, next+3, next+4, next+5))
		args = append(args, term, term, term, term, term, term)
		next += 6
	}
	if q.Status != "" {
		add("i.status = $%d", q.Status)
	}
	if q.Category != "" {
		add("i.category = $%d", q.Category)
	}
	if q.CompanyID != "" {
		add("i.company_id = $%d::uuid", q.CompanyID)
	}
	if q.Source != "" {
		add("i.source = $%d", q.Source)
	}
	filter := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM support_issues i
		LEFT JOIN campaigns c ON c.id = i.campaign_id
		LEFT JOIN gift_orders go ON go.id = i.order_id
		LEFT JOIN companies co ON co.id = i.company_id
		WHERE `+filter, args...).Scan(&total); err != nil {
		return AdminIssuePage{}, err
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT i.id::text, i.reference, i.category, i.status, i.source,
		  COALESCE(c.public_ref,''), COALESCE(go.reference,''), i.created_at, i.updated_at, i.resolved_at,
		  COALESCE(i.company_id::text,''), COALESCE(co.display_name,''), i.contact_name, i.contact_email,
		  (SELECT count(*) FROM support_issue_attachments a WHERE a.issue_id=i.id)
		FROM support_issues i
		LEFT JOIN campaigns c ON c.id = i.campaign_id
		LEFT JOIN gift_orders go ON go.id = i.order_id
		LEFT JOIN companies co ON co.id = i.company_id
		WHERE %s
		ORDER BY i.created_at DESC
		LIMIT $%d OFFSET $%d`, filter, next, next+1), listArgs...)
	if err != nil {
		return AdminIssuePage{}, err
	}
	defer rows.Close()
	items := []AdminIssueRow{}
	for rows.Next() {
		row, err := scanAdminRow(rows)
		if err != nil {
			return AdminIssuePage{}, err
		}
		items = append(items, row)
	}
	if items == nil {
		items = []AdminIssueRow{}
	}
	return AdminIssuePage{Items: items, Page: page, PageSize: pageSize, Total: total}, rows.Err()
}

func (s *Service) AdminGet(ctx context.Context, adminID, issueID string) (AdminIssueDetail, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AdminIssueDetail{}, err
	}
	var cat, status, source, campRef, orderRef string
	var created, updated time.Time
	var resolved, delivered *time.Time
	var message string
	var rawCtx []byte
	var row AdminIssueRow
	err := s.pool.QueryRow(ctx, `
		SELECT i.id::text, i.reference, i.category, i.status, i.source,
		  COALESCE(c.public_ref,''), COALESCE(go.reference,''), i.created_at, i.updated_at, i.resolved_at,
		  COALESCE(i.company_id::text,''), COALESCE(co.display_name,''), i.contact_name, i.contact_email,
		  (SELECT count(*) FROM support_issue_attachments a WHERE a.issue_id=i.id),
		  i.message, i.order_delivered_at, i.context
		FROM support_issues i
		LEFT JOIN campaigns c ON c.id = i.campaign_id
		LEFT JOIN gift_orders go ON go.id = i.order_id
		LEFT JOIN companies co ON co.id = i.company_id
		WHERE i.id=$1::uuid
	`, issueID).Scan(
		&row.ID, &row.Reference, &cat, &status, &source,
		&campRef, &orderRef, &created, &updated, &resolved,
		&row.CompanyID, &row.CompanyName, &row.ContactName, &row.ContactEmail, &row.AttachmentCount,
		&message, &delivered, &rawCtx,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminIssueDetail{}, platform.ErrNotFound
	}
	if err != nil {
		return AdminIssueDetail{}, err
	}
	row.IssueSummary = scanSummary(row.ID, row.Reference, cat, status, source, campRef, orderRef, created, updated, resolved)
	notes, err := s.adminNotes(ctx, issueID)
	if err != nil {
		return AdminIssueDetail{}, err
	}
	attachments, err := s.attachmentMeta(ctx, issueID)
	if err != nil {
		return AdminIssueDetail{}, err
	}
	ctxMap := map[string]any{}
	_ = jsonUnmarshal(rawCtx, &ctxMap)
	detail := AdminIssueDetail{
		AdminIssueRow: row, Message: message, Notes: notes, Attachments: attachments, Context: ctxMap,
	}
	if delivered != nil {
		detail.OrderDeliveredAt = delivered.UTC().Format(time.RFC3339)
	}
	return detail, nil
}

func (s *Service) AdminSetStatus(ctx context.Context, adminID, issueID, status, requestID string) error {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	if !validStatus(status) {
		return &platform.ValidationError{Fields: map[string]string{"status": "Choose a valid status."}}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		var companyID string
		var resolved *time.Time
		if status == StatusResolved {
			now := s.now().UTC()
			resolved = &now
		}
		tag, err := tx.Exec(ctx, `
			UPDATE support_issues SET status=$2, resolved_at=$3 WHERE id=$1::uuid AND status <> $2
		`, issueID, status, resolved)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			_ = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM support_issues WHERE id=$1::uuid)`, issueID).Scan(&exists)
			if !exists {
				return platform.ErrNotFound
			}
			return nil
		}
		_ = tx.QueryRow(ctx, `SELECT COALESCE(company_id::text,'') FROM support_issues WHERE id=$1::uuid`, issueID).Scan(&companyID)
		return audit(ctx, tx, adminID, companyID, "support_issue.status", issueID, requestID, map[string]any{"status": status})
	})
}

func (s *Service) AdminAddNote(ctx context.Context, adminID, issueID, body, requestID string) (AdminNote, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AdminNote{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return AdminNote{}, &platform.ValidationError{Fields: map[string]string{"body": "Enter a note."}}
	}
	var out AdminNote
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var companyID string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(company_id::text,'') FROM support_issues WHERE id=$1::uuid`, issueID).Scan(&companyID); errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		} else if err != nil {
			return err
		}
		var created time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO support_issue_notes (issue_id, admin_user_id, body)
			VALUES ($1::uuid, $2::uuid, $3) RETURNING id::text, created_at
		`, issueID, adminID, body).Scan(&out.ID, &created); err != nil {
			return err
		}
		out.Body = body
		out.CreatedAt = created.UTC().Format(time.RFC3339)
		return audit(ctx, tx, adminID, companyID, "support_issue.note", issueID, requestID, map[string]any{"noteId": out.ID})
	})
	return out, err
}

func (s *Service) OpenAttachment(ctx context.Context, adminID, issueID, attachmentID string, recipientEmail, companyUserID, companyID string) ([]byte, string, error) {
	var storageKey, contentType, ownerCompany string
	err := s.pool.QueryRow(ctx, `
		SELECT a.storage_key, a.content_type, COALESCE(i.company_id::text,'')
		FROM support_issue_attachments a
		JOIN support_issues i ON i.id = a.issue_id
		WHERE a.id=$1::uuid AND a.issue_id=$2::uuid
	`, attachmentID, issueID).Scan(&storageKey, &contentType, &ownerCompany)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", platform.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	if adminID != "" {
		if err := s.requireAdmin(ctx, adminID); err != nil {
			return nil, "", err
		}
	} else if companyUserID != "" {
		if err := s.requireCompany(ctx, companyUserID, companyID); err != nil {
			return nil, "", err
		}
		if ownerCompany != companyID {
			return nil, "", platform.ErrNotFound
		}
		var source string
		_ = s.pool.QueryRow(ctx, `SELECT source FROM support_issues WHERE id=$1::uuid`, issueID).Scan(&source)
		if source != SourceHR {
			return nil, "", platform.ErrNotFound
		}
	} else if recipientEmail != "" {
		var ok bool
		_ = s.pool.QueryRow(ctx, `
			SELECT EXISTS(
			  SELECT 1 FROM support_issues i
			  JOIN recipients r ON r.id = i.recipient_id
			  WHERE i.id=$1::uuid AND r.email_normalized=lower(btrim($2))
			)
		`, issueID, recipientEmail).Scan(&ok)
		if !ok {
			return nil, "", platform.ErrNotFound
		}
	} else {
		return nil, "", platform.ErrForbidden
	}
	if s.files == nil {
		return nil, "", platform.ErrNotFound
	}
	body, err := s.files.Open(ctx, storageKey)
	return body, contentType, err
}

func (s *Service) adminNotes(ctx context.Context, issueID string) ([]AdminNote, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT n.id::text, n.body, n.created_at, COALESCE(u.email,'')
		FROM support_issue_notes n
		LEFT JOIN users u ON u.id = n.admin_user_id
		WHERE n.issue_id=$1::uuid
		ORDER BY n.created_at DESC
	`, issueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminNote{}
	for rows.Next() {
		var item AdminNote
		var created time.Time
		if err := rows.Scan(&item.ID, &item.Body, &created, &item.AdminEmail); err != nil {
			return nil, err
		}
		item.CreatedAt = created.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) attachmentMeta(ctx context.Context, issueID string) ([]AttachmentMeta, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, content_type, byte_size, sort_order FROM support_issue_attachments
		WHERE issue_id=$1::uuid ORDER BY sort_order, created_at
	`, issueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AttachmentMeta{}
	for rows.Next() {
		var item AttachmentMeta
		if err := rows.Scan(&item.ID, &item.ContentType, &item.ByteSize, &item.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) requireAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id=$1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}

func pageBounds(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 25
	}
	return page, pageSize
}

func scanAdminRow(rows pgx.Rows) (AdminIssueRow, error) {
	var row AdminIssueRow
	var cat, status, source, campRef, orderRef string
	var created, updated time.Time
	var resolved *time.Time
	if err := rows.Scan(
		&row.ID, &row.Reference, &cat, &status, &source,
		&campRef, &orderRef, &created, &updated, &resolved,
		&row.CompanyID, &row.CompanyName, &row.ContactName, &row.ContactEmail, &row.AttachmentCount,
	); err != nil {
		return row, err
	}
	row.IssueSummary = scanSummary(row.ID, row.Reference, cat, status, source, campRef, orderRef, created, updated, resolved)
	return row, nil
}

func jsonUnmarshal(raw []byte, out any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}