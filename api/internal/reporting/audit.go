package reporting

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

)

// ListAudit returns searchable paginated audit history for admins.
func (s *Service) ListAudit(ctx context.Context, adminID string, query AuditQuery) (AuditPage, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AuditPage{}, err
	}
	return s.listAudit(ctx, query)
}

func (s *Service) listAudit(ctx context.Context, query AuditQuery) (AuditPage, error) {
	page, pageSize := pageBounds(query.Page, query.PageSize)
	parts := []string{"WHERE true"}
	args := []any{}
	next := 1
	if strings.TrimSpace(query.Q) != "" {
		q := likeSafe(query.Q)
		parts = append(parts, fmt.Sprintf(` AND (a.action ILIKE '%%' || $%d || '%%' ESCAPE '\' OR a.entity_type ILIKE '%%' || $%d || '%%' ESCAPE '\' OR a.entity_id::text ILIKE '%%' || $%d || '%%' ESCAPE '\' OR COALESCE(u.email,'') ILIKE '%%' || $%d || '%%' ESCAPE '\')`, next, next, next, next))
		args = append(args, q)
		next++
	}
	if query.CompanyID != "" {
		parts = append(parts, fmt.Sprintf(" AND a.company_id = $%d::uuid", next))
		args = append(args, query.CompanyID)
		next++
	}
	where := strings.Join(parts, " ")
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_log a
		LEFT JOIN users u ON u.id = a.actor_user_id
		`+where, args...).Scan(&total); err != nil {
		return AuditPage{}, err
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	limitPos := len(args) + 1
	offsetPos := len(args) + 2
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT a.id::text, a.occurred_at, a.action, a.entity_type, a.entity_id::text,
		  COALESCE(a.company_id::text,''), COALESCE(co.display_name,''), COALESCE(u.email,''), COALESCE(a.metadata::text,'')
		FROM audit_log a
		LEFT JOIN users u ON u.id = a.actor_user_id
		LEFT JOIN companies co ON co.id = a.company_id
		%s ORDER BY a.occurred_at DESC LIMIT $%d OFFSET $%d`, where, limitPos, offsetPos), listArgs...)
	if err != nil {
		return AuditPage{}, err
	}
	defer rows.Close()
	items := []AuditEntry{}
	for rows.Next() {
		var item AuditEntry
		var occurred time.Time
		var meta string
		if err := rows.Scan(&item.ID, &occurred, &item.Action, &item.EntityType, &item.EntityID, &item.CompanyID, &item.CompanyName, &item.ActorEmail, &meta); err != nil {
			return AuditPage{}, err
		}
		item.OccurredAt = occurred.UTC().Format(time.RFC3339)
		item.Summary = auditSummary(item.Action, meta)
		items = append(items, item)
	}
	return AuditPage{Items: items, Page: page, PageSize: pageSize, Total: total}, rows.Err()
}

func auditSummary(action, metadata string) string {
	if metadata == "" || metadata == "{}" {
		return action
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
		return action
	}
	if invoice, ok := fields["invoiceNumber"].(string); ok && invoice != "" {
		return action + " · " + invoice
	}
	if from, ok := fields["from"].(string); ok {
		if to, ok := fields["to"].(string); ok {
			return action + " · " + from + " → " + to
		}
	}
	return action
}