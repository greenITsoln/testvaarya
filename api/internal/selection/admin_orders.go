package selection

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"varyaa/api/internal/platform"
)

// AdminListQuery filters the operational orders table.
type AdminListQuery struct {
	CompanyID    string
	CampaignID   string
	Status       string
	DeliveryMode string
	Search       string
	Page         int
	PageSize     int
}

// AdminOrderRow is one row in the Admin list.
type AdminOrderRow struct {
	ID             string `json:"id"`
	Reference      string `json:"reference"`
	CompanyID      string `json:"companyId"`
	CompanyName    string `json:"companyName"`
	CampaignID     string `json:"campaignId"`
	CampaignName   string `json:"campaignName"`
	CampaignRef    string `json:"campaignRef"`
	RecipientName  string `json:"recipientName"`
	RecipientEmail string `json:"recipientEmail"`
	RecipientPhone string `json:"recipientPhone"`
	ProductName    string `json:"productName"`
	VariantLabel   string `json:"variantLabel"`
	DeliveryMode   string `json:"deliveryMode"`
	Status         string `json:"status"`
	StatusLabel    string `json:"statusLabel"`
	DeliveredAt    string `json:"deliveredAt,omitempty"`
	Committed      bool   `json:"committed"`
	DigitalReady   bool   `json:"digitalManualFulfillment"`
	FailedAttempts int    `json:"failedDeliveryAttempts"`
	UpdatedAt      string `json:"updatedAt"`
}

// AdminOrderPage is a paginated Admin list.
type AdminOrderPage struct {
	Items      []AdminOrderRow `json:"items"`
	Page       int             `json:"page"`
	PageSize   int             `json:"pageSize"`
	Total      int             `json:"total"`
	Companies  []AdminFilter   `json:"companies"`
	Campaigns  []AdminFilter   `json:"campaigns"`
	Offices    []AdminFilter   `json:"offices"`
}

// AdminFilter is a select option scoped to visible orders.
type AdminFilter struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AdminHistoryEntry records one status change with actor attribution.
type AdminHistoryEntry struct {
	Status     string `json:"status"`
	Label      string `json:"label"`
	ActorName  string `json:"actorName,omitempty"`
	Note       string `json:"note,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

// AdminDeliveryAttempt is a failed or rescheduled try.
type AdminDeliveryAttempt struct {
	AttemptNumber int    `json:"attemptNumber"`
	Outcome       string `json:"outcome"`
	Note          string `json:"note"`
	ActorName     string `json:"actorName,omitempty"`
	CreatedAt     string `json:"createdAt"`
}

// AdminOrderDetail is the full operational view for one order.
type AdminOrderDetail struct {
	AdminOrderRow
	SelectionID      string                 `json:"selectionId"`
	Bundle           []string               `json:"bundle"`
	DeliveryWindow   string                 `json:"deliveryWindow"`
	DigitalFulfilled string                 `json:"digitalFulfilledAt,omitempty"`
	Reselection      bool                   `json:"reselectionRequired"`
	Address          *Address               `json:"address,omitempty"`
	Office           *OfficeView            `json:"office,omitempty"`
	History          []AdminHistoryEntry    `json:"history"`
	DeliveryAttempts []AdminDeliveryAttempt `json:"deliveryAttempts"`
}

// BulkStatusInput updates many orders at once.
type BulkStatusInput struct {
	OrderIDs       []string `json:"orderIds"`
	Status         string   `json:"status"`
	Note           string   `json:"note"`
	IdempotencyKey string   `json:"idempotencyKey"`
}

// BulkStatusResult returns per-order outcomes.
type BulkStatusResult struct {
	Updated []string `json:"updated"`
	Skipped []string `json:"skipped"`
	Replay  bool     `json:"repeated"`
}

// DeliveryAttemptInput records a failed delivery try.
type DeliveryAttemptInput struct {
	Note string `json:"note"`
}

// DigitalFulfillInput marks manual digital arrangement.
type DigitalFulfillInput struct {
	Note string `json:"note"`
}

// AdminOrders lists gift orders for operational fulfilment.
func (s *Service) AdminOrders(ctx context.Context, query AdminListQuery) (AdminOrderPage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 || query.PageSize > 100 {
		query.PageSize = 25
	}
	if query.Status != "" && StatusLabel(query.Status) == "" {
		return AdminOrderPage{}, invalid(map[string]string{"status": "Choose a delivery status."})
	}
	if query.DeliveryMode != "" && query.DeliveryMode != "individual" && query.DeliveryMode != "office" && query.DeliveryMode != "digital" {
		return AdminOrderPage{}, invalid(map[string]string{"deliveryMode": "Choose individual, office or digital."})
	}
	page := AdminOrderPage{Page: query.Page, PageSize: query.PageSize, Items: []AdminOrderRow{}}
	where, args := adminWhere(query)
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM gift_orders go JOIN gift_selections gs ON gs.id = go.selection_id JOIN companies co ON co.id = go.company_id JOIN campaigns c ON c.id = go.campaign_id JOIN recipients r ON r.id = go.recipient_id LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id `+where, args...).Scan(&total); err != nil {
		return AdminOrderPage{}, err
	}
	page.Total = total
	listArgs := append(args, query.PageSize, (query.Page-1)*query.PageSize)
	rows, err := s.pool.Query(ctx, `
		SELECT go.id::text, go.reference, go.company_id::text, co.display_name, go.campaign_id::text, c.name, c.public_ref,
		  r.name, lower(COALESCE(cc.email, r.email_normalized)), COALESCE(cc.phone, r.phone),
		  gs.product_name, gs.variant_label, gs.delivery_mode, go.status, go.delivered_at, go.committed_at IS NOT NULL,
		  gs.delivery_mode = 'digital' AND go.digital_fulfilled_at IS NULL,
		  (SELECT count(*)::int FROM gift_order_delivery_attempts da WHERE da.order_id = go.id AND da.outcome = 'failed'),
		  go.updated_at
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		JOIN companies co ON co.id = go.company_id
		JOIN campaigns c ON c.id = go.campaign_id
		JOIN recipients r ON r.id = go.recipient_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
		`+where+`
		ORDER BY go.updated_at DESC, go.reference DESC
		LIMIT $`+fmt.Sprint(len(listArgs)-1)+` OFFSET $`+fmt.Sprint(len(listArgs)), listArgs...)
	if err != nil {
		return AdminOrderPage{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var row AdminOrderRow
		var delivered *time.Time
		var updated time.Time
		if err := rows.Scan(&row.ID, &row.Reference, &row.CompanyID, &row.CompanyName, &row.CampaignID, &row.CampaignName, &row.CampaignRef,
			&row.RecipientName, &row.RecipientEmail, &row.RecipientPhone, &row.ProductName, &row.VariantLabel, &row.DeliveryMode, &row.Status,
			&delivered, &row.Committed, &row.DigitalReady, &row.FailedAttempts, &updated); err != nil {
			return AdminOrderPage{}, err
		}
		if delivered != nil {
			row.DeliveredAt = delivered.UTC().Format(time.RFC3339)
		}
		row.StatusLabel = StatusLabel(row.Status)
		row.UpdatedAt = updated.UTC().Format(time.RFC3339)
		page.Items = append(page.Items, row)
	}
	if err := rows.Err(); err != nil {
		return AdminOrderPage{}, err
	}
	companies, campaigns, err := s.adminFilters(ctx, query.CompanyID)
	if err != nil {
		return AdminOrderPage{}, err
	}
	page.Companies = companies
	page.Campaigns = campaigns
	offices, err := s.AdminOffices(ctx, query.CompanyID, query.CampaignID)
	if err != nil {
		return AdminOrderPage{}, err
	}
	page.Offices = offices
	return page, nil
}

func adminWhere(query AdminListQuery) (string, []any) {
	parts := []string{"WHERE true"}
	args := []any{}
	next := 1
	add := func(sql string, value any) {
		parts = append(parts, fmt.Sprintf(sql, next))
		args = append(args, value)
		next++
	}
	if query.CompanyID != "" {
		add(" AND go.company_id = $%d::uuid", query.CompanyID)
	}
	if query.CampaignID != "" {
		add(" AND go.campaign_id = $%d::uuid", query.CampaignID)
	}
	if query.Status != "" {
		add(" AND go.status = $%d", query.Status)
	}
	if query.DeliveryMode != "" {
		add(" AND gs.delivery_mode = $%d", query.DeliveryMode)
	}
	search := strings.TrimSpace(query.Search)
	if search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		parts = append(parts, fmt.Sprintf(` AND (
		  lower(go.reference) LIKE $%d OR lower(r.name) LIKE $%d OR lower(COALESCE(cc.email, r.email_normalized)) LIKE $%d
		)`, next, next+1, next+2))
		args = append(args, pattern, pattern, pattern)
	}
	return strings.Join(parts, ""), args
}

func (s *Service) adminFilters(ctx context.Context, companyID string) ([]AdminFilter, []AdminFilter, error) {
	companySQL := `
		SELECT DISTINCT co.id::text, co.display_name
		FROM gift_orders go JOIN companies co ON co.id = go.company_id
		ORDER BY co.display_name`
	campaignSQL := `
		SELECT DISTINCT c.id::text, c.name || ' · ' || c.public_ref
		FROM gift_orders go JOIN campaigns c ON c.id = go.campaign_id
		WHERE ($1 = '' OR go.company_id = $1::uuid)
		ORDER BY 2`
	companies, err := scanFilters(ctx, s.pool, companySQL)
	if err != nil {
		return nil, nil, err
	}
	campaigns, err := scanFilters(ctx, s.pool, campaignSQL, companyID)
	if err != nil {
		return nil, nil, err
	}
	return companies, campaigns, nil
}

func scanFilters(ctx context.Context, q rowQuery, sql string, args ...any) ([]AdminFilter, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminFilter{}
	for rows.Next() {
		var item AdminFilter
		if err := rows.Scan(&item.ID, &item.Label); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// AdminOrder returns operational detail for one order.
func (s *Service) AdminOrder(ctx context.Context, orderID string) (AdminOrderDetail, error) {
	var base AdminOrderRow
	var bundle []string
	var selectionID string
	var digital *time.Time
	var delivered *time.Time
	var updated time.Time
	var reselection bool
	var deliveryWindow string
	err := s.pool.QueryRow(ctx, `
		SELECT go.id::text, go.reference, go.company_id::text, co.display_name, go.campaign_id::text, c.name, c.public_ref,
		  r.name, lower(COALESCE(cc.email, r.email_normalized)), COALESCE(cc.phone, r.phone),
		  gs.product_name, gs.variant_label, gs.delivery_mode, go.status, go.delivered_at, go.committed_at IS NOT NULL,
		  gs.delivery_mode = 'digital' AND go.digital_fulfilled_at IS NULL,
		  (SELECT count(*)::int FROM gift_order_delivery_attempts da WHERE da.order_id = go.id AND da.outcome = 'failed'),
		  go.updated_at, gs.bundle_contents, gs.id::text, go.delivery_window, go.digital_fulfilled_at, gs.needs_reselection
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		JOIN companies co ON co.id = go.company_id
		JOIN campaigns c ON c.id = go.campaign_id
		JOIN recipients r ON r.id = go.recipient_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
		WHERE go.id=$1::uuid
	`, orderID).Scan(&base.ID, &base.Reference, &base.CompanyID, &base.CompanyName, &base.CampaignID, &base.CampaignName, &base.CampaignRef,
		&base.RecipientName, &base.RecipientEmail, &base.RecipientPhone, &base.ProductName, &base.VariantLabel, &base.DeliveryMode, &base.Status,
		&delivered, &base.Committed, &base.DigitalReady, &base.FailedAttempts, &updated, &bundle, &selectionID, &deliveryWindow, &digital, &reselection)
	if errors.Is(err, pgx.ErrNoRows) {
		return AdminOrderDetail{}, platform.ErrNotFound
	}
	if err != nil {
		return AdminOrderDetail{}, err
	}
	if delivered != nil {
		base.DeliveredAt = delivered.UTC().Format(time.RFC3339)
	}
	base.StatusLabel = StatusLabel(base.Status)
	base.UpdatedAt = updated.UTC().Format(time.RFC3339)
	detail := AdminOrderDetail{
		AdminOrderRow: base, SelectionID: selectionID, Bundle: bundle, DeliveryWindow: deliveryWindow,
		Reselection: reselection, History: []AdminHistoryEntry{}, DeliveryAttempts: []AdminDeliveryAttempt{},
	}
	if bundle == nil {
		detail.Bundle = []string{}
	}
	if digital != nil {
		detail.DigitalFulfilled = digital.UTC().Format(time.RFC3339)
	}
	employee, err := s.orderByID(ctx, s.pool, "", orderID)
	if err != nil {
		return AdminOrderDetail{}, err
	}
	detail.Address = employee.Address
	detail.Office = employee.Office
	rows, err := s.pool.Query(ctx, `
		SELECT h.status, h.note, h.created_at, COALESCE(u.display_name, '')
		FROM gift_order_status_history h
		LEFT JOIN users u ON u.id = h.actor_user_id
		WHERE h.order_id=$1::uuid
		ORDER BY h.created_at, h.id
	`, orderID)
	if err != nil {
		return AdminOrderDetail{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry AdminHistoryEntry
		var at time.Time
		if err := rows.Scan(&entry.Status, &entry.Note, &at, &entry.ActorName); err != nil {
			return AdminOrderDetail{}, err
		}
		entry.Label = StatusLabel(entry.Status)
		entry.CreatedAt = at.UTC().Format(time.RFC3339)
		detail.History = append(detail.History, entry)
	}
	rows.Close()
	attemptRows, err := s.pool.Query(ctx, `
		SELECT da.attempt_number, da.outcome, da.note, da.created_at, COALESCE(u.display_name, '')
		FROM gift_order_delivery_attempts da
		LEFT JOIN users u ON u.id = da.actor_user_id
		WHERE da.order_id=$1::uuid
		ORDER BY da.attempt_number
	`, orderID)
	if err != nil {
		return AdminOrderDetail{}, err
	}
	defer attemptRows.Close()
	for attemptRows.Next() {
		var item AdminDeliveryAttempt
		var at time.Time
		if err := attemptRows.Scan(&item.AttemptNumber, &item.Outcome, &item.Note, &at, &item.ActorName); err != nil {
			return AdminOrderDetail{}, err
		}
		item.CreatedAt = at.UTC().Format(time.RFC3339)
		detail.DeliveryAttempts = append(detail.DeliveryAttempts, item)
	}
	return detail, attemptRows.Err()
}

// BulkSetOrderStatus applies one status to many orders in one transaction.
func (s *Service) BulkSetOrderStatus(ctx context.Context, actor string, in BulkStatusInput) (BulkStatusResult, error) {
	if StatusLabel(in.Status) == "" {
		return BulkStatusResult{}, invalid(map[string]string{"status": "Choose a delivery status."})
	}
	if len(in.OrderIDs) == 0 {
		return BulkStatusResult{}, invalid(map[string]string{"orderIds": "Choose at least one order."})
	}
	if len(in.OrderIDs) > 100 {
		return BulkStatusResult{}, invalid(map[string]string{"orderIds": "Choose up to 100 orders at a time."})
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	result := BulkStatusResult{Updated: []string{}, Skipped: []string{}}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if key != "" {
			var stored int
			err := tx.QueryRow(ctx, `SELECT order_count FROM gift_order_bulk_operations WHERE idempotency_key=$1`, key).Scan(&stored)
			if err == nil {
				result.Replay = true
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		seen := map[string]struct{}{}
		for _, id := range in.OrderIDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, ok := seen[id]; ok {
				result.Skipped = append(result.Skipped, id)
				continue
			}
			seen[id] = struct{}{}
			changed, err := s.applyOrderStatus(ctx, tx, actor, id, in.Status, in.Note, "")
			if errors.Is(err, platform.ErrNotFound) {
				result.Skipped = append(result.Skipped, id)
				continue
			}
			if err != nil {
				return err
			}
			if changed {
				result.Updated = append(result.Updated, id)
			} else {
				result.Skipped = append(result.Skipped, id)
			}
		}
		if key != "" && !result.Replay {
			if _, err := tx.Exec(ctx, `
				INSERT INTO gift_order_bulk_operations (idempotency_key, actor_user_id, status, note, order_count)
				VALUES ($1, $2::uuid, $3, $4, $5)
			`, key, actor, in.Status, strings.TrimSpace(in.Note), len(result.Updated)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return BulkStatusResult{}, err
	}
	if result.Updated == nil {
		result.Updated = []string{}
	}
	if result.Skipped == nil {
		result.Skipped = []string{}
	}
	return result, nil
}

// RecordDeliveryAttempt stores a failed or rescheduled delivery try.
func (s *Service) RecordDeliveryAttempt(ctx context.Context, actor, orderID string, in DeliveryAttemptInput) (AdminOrderDetail, error) {
	note := strings.TrimSpace(in.Note)
	if note == "" {
		return AdminOrderDetail{}, invalid(map[string]string{"note": "Add a short note for the attempt."})
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var companyID, campaignID, mode string
		err := tx.QueryRow(ctx, `
			SELECT go.company_id::text, go.campaign_id::text, gs.delivery_mode
			FROM gift_orders go JOIN gift_selections gs ON gs.id = go.selection_id
			WHERE go.id=$1::uuid
			FOR UPDATE OF go
		`, orderID).Scan(&companyID, &campaignID, &mode)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if mode == "digital" {
			return fail(http.StatusConflict, "not_physical", "Digital gifts do not use delivery attempts.")
		}
		var attempts int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM gift_order_delivery_attempts WHERE order_id=$1::uuid AND outcome='failed'`, orderID).Scan(&attempts); err != nil {
			return err
		}
		number := attempts + 1
		if _, err := tx.Exec(ctx, `
			INSERT INTO gift_order_delivery_attempts (order_id, company_id, attempt_number, outcome, note, actor_user_id)
			VALUES ($1::uuid, $2::uuid, $3, 'failed', $4, NULLIF($5, '')::uuid)
		`, orderID, companyID, number, note, actor); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actor, companyID, "order.delivery_attempt", "gift_order", orderID, map[string]any{"outcome": "failed", "attempt": number}); err != nil {
			return err
		}
		summary := fmt.Sprintf("Delivery attempt %d failed.", number)
		eventType := "order.delivery_failed"
		if number >= 2 {
			eventType = "order.delivery_follow_up"
			summary = "Two delivery attempts failed. HR follow-up is required."
			kind := "delivery_follow_up:" + orderID
			if _, err := tx.Exec(ctx, `
				INSERT INTO operational_exceptions (company_id, campaign_id, kind, notes)
				VALUES ($1::uuid, $2::uuid, $3, $4)
				ON CONFLICT (campaign_id, kind) WHERE status = 'open' AND campaign_id IS NOT NULL DO NOTHING
			`, companyID, campaignID, kind, "Two delivery attempts failed. Contact the company HR representative for address help without sharing the employee home address."); err != nil {
				return err
			}
		}
		if err := s.orderAlert(ctx, tx, eventType, orderID, summary, companyID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return AdminOrderDetail{}, err
	}
	return s.AdminOrder(ctx, orderID)
}

// MarkDigitalFulfilled records manual digital gift arrangement.
func (s *Service) MarkDigitalFulfilled(ctx context.Context, actor, orderID string, in DigitalFulfillInput) (AdminOrderDetail, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var companyID, mode string
		var fulfilled *time.Time
		err := tx.QueryRow(ctx, `
			SELECT go.company_id::text, gs.delivery_mode, go.digital_fulfilled_at
			FROM gift_orders go JOIN gift_selections gs ON gs.id = go.selection_id
			WHERE go.id=$1::uuid
			FOR UPDATE OF go
		`, orderID).Scan(&companyID, &mode, &fulfilled)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if mode != "digital" {
			return fail(http.StatusConflict, "not_digital", "Only digital gifts use manual fulfilment.")
		}
		if fulfilled != nil {
			return nil
		}
		now := s.nowUTC()
		if _, err := tx.Exec(ctx, `UPDATE gift_orders SET digital_fulfilled_at=$2 WHERE id=$1::uuid`, orderID, now); err != nil {
			return err
		}
		status := "delivered"
		if _, err := s.applyOrderStatus(ctx, tx, actor, orderID, status, strings.TrimSpace(in.Note), ""); err != nil {
			return err
		}
		return s.audit(ctx, tx, actor, companyID, "order.digital_fulfilled", "gift_order", orderID, map[string]any{"note": in.Note})
	})
	if err != nil {
		return AdminOrderDetail{}, err
	}
	return s.AdminOrder(ctx, orderID)
}

func (s *Service) applyOrderStatus(ctx context.Context, tx pgx.Tx, actor, orderID, status, note, expectedUpdated string) (bool, error) {
	if StatusLabel(status) == "" {
		return false, invalid(map[string]string{"status": "Choose a delivery status."})
	}
	var current, companyID, email string
	var committed, delivered *time.Time
	var updated time.Time
	err := tx.QueryRow(ctx, `
		SELECT go.status, go.company_id::text, go.committed_at, go.delivered_at, go.updated_at,
		  lower(COALESCE(cc.email, r.email_normalized))
		FROM gift_orders go
		JOIN recipients r ON r.id = go.recipient_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
		WHERE go.id=$1::uuid
		FOR UPDATE OF go
	`, orderID).Scan(&current, &companyID, &committed, &delivered, &updated, &email)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, platform.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	if expectedUpdated != "" && updated.UTC().Format(time.RFC3339Nano) != expectedUpdated {
		return false, fail(http.StatusConflict, "stale_order", "This order changed. Refresh and try again.")
	}
	if current == status {
		return false, nil
	}
	committedAt := committed
	if CommittedStatus(status) && committedAt == nil {
		now := s.nowUTC()
		committedAt = &now
	}
	deliveredAt := delivered
	if status == "delivered" && deliveredAt == nil {
		now := s.nowUTC()
		deliveredAt = &now
	}
	if _, err := tx.Exec(ctx, `UPDATE gift_orders SET status=$2, committed_at=$3, delivered_at=$4 WHERE id=$1::uuid`, orderID, status, committedAt, deliveredAt); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO gift_order_status_history (order_id, status, actor_user_id, note)
		VALUES ($1::uuid, $2, NULLIF($3, '')::uuid, $4)
	`, orderID, status, actor, strings.TrimSpace(note)); err != nil {
		return false, err
	}
	if err := s.audit(ctx, tx, actor, companyID, "order.status", "gift_order", orderID, map[string]any{"from": current, "to": status}); err != nil {
		return false, err
	}
	_ = email
	return true, nil
}

func (s *Service) orderAlert(ctx context.Context, tx rowQuery, eventType, orderID, summary, companyID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ($1, 'gift_order', $2, $3, '/internal/admin/orders', NULLIF($4, '')::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, eventType, orderID, summary, companyID)
	return err
}