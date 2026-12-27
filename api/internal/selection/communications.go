package selection

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"varyaa/api/internal/platform"
)

// AdminCommQuery filters the operational communications table.
type AdminCommQuery struct {
	CompanyID           string
	CampaignID          string
	InvitationStatus    string
	PendingSelection    bool
	ReminderDue         bool
	ReminderNotDue      bool
	Page                int
	PageSize            int
	WebOrigin           string
}

// AdminCommRow is one recipient communication line.
type AdminCommRow struct {
	CampaignID         string `json:"campaignId"`
	RecipientID        string `json:"recipientId"`
	CompanyID          string `json:"companyId"`
	CompanyName        string `json:"companyName"`
	CampaignName       string `json:"campaignName"`
	CampaignRef        string `json:"campaignRef"`
	Name               string `json:"name"`
	Email              string `json:"email"`
	Phone              string `json:"phone"`
	SelectionStatus    string `json:"selectionStatus"`
	InvitationStatus   string `json:"invitationStatus"`
	ReminderCount      int    `json:"reminderCount"`
	InviteEligible     bool   `json:"inviteEligible"`
	ReminderEligible   bool   `json:"reminderEligible"`
	SuggestedReminder  int    `json:"suggestedReminderDay,omitempty"`
	DeadlineLabel      string `json:"deadlineLabel"`
	LoginURL           string `json:"loginUrl"`
	InviteMessage      string `json:"inviteMessage"`
	ReminderMessage    string `json:"reminderMessage"`
	WhatsAppInviteURL  string `json:"whatsappInviteUrl,omitempty"`
	WhatsAppReminderURL string `json:"whatsappReminderUrl,omitempty"`
}

// AdminCommPage is a paginated Admin communications view.
type AdminCommPage struct {
	Items     []AdminCommRow `json:"items"`
	Page      int            `json:"page"`
	PageSize  int            `json:"pageSize"`
	Total     int            `json:"total"`
	Companies []AdminFilter  `json:"companies"`
	Campaigns []AdminFilter  `json:"campaigns"`
}

// MarkCommunicationInput records a manual send.
type MarkCommunicationInput struct {
	Kind               string `json:"kind"`
	IdempotencyKey     string `json:"idempotencyKey"`
	ReminderWindowDays int    `json:"reminderWindowDays"`
}

// MarkCommunicationResult returns duplicate protection metadata.
type MarkCommunicationResult struct {
	InvitationStatus string `json:"invitationStatus"`
	ReminderCount    int    `json:"reminderCount"`
	Repeated         bool   `json:"repeated"`
}

const commEligibleFrom = `
	FROM campaign_participants cp
	JOIN campaigns c ON c.id = cp.campaign_id AND c.company_id = cp.company_id
	JOIN companies co ON co.id = cp.company_id
	JOIN recipients r ON r.id = cp.recipient_id AND r.company_id = cp.company_id
	LEFT JOIN campaign_contacts cc ON cc.campaign_id = cp.campaign_id AND cc.recipient_id = cp.recipient_id
	LEFT JOIN funded_participations fp ON fp.campaign_id = cp.campaign_id AND fp.recipient_id = cp.recipient_id
	LEFT JOIN recipient_communication_state rcs ON rcs.campaign_id = cp.campaign_id AND rcs.recipient_id = cp.recipient_id
`

func commWhere(query AdminCommQuery) (string, []any) {
	parts := []string{`
		WHERE cp.lifecycle = 'active'
		  AND c.status IN ('live', 'selection_closed')
		  AND fp.id IS NOT NULL
		  AND fp.state NOT IN ('superseded', 'settled', 'expired')
		  AND (cc.recipient_id IS NULL OR cc.email_verified_at IS NOT NULL)
	`}
	args := []any{}
	next := 1
	add := func(sql string, value any) {
		parts = append(parts, fmt.Sprintf(sql, next))
		args = append(args, value)
		next++
	}
	if query.CompanyID != "" {
		add(" AND cp.company_id = $%d::uuid", query.CompanyID)
	}
	if query.CampaignID != "" {
		add(" AND cp.campaign_id = $%d::uuid", query.CampaignID)
	}
	switch query.InvitationStatus {
	case "pending":
		parts = append(parts, " AND COALESCE(rcs.invitation_status, 'pending') = 'pending'")
	case "sent":
		parts = append(parts, " AND rcs.invitation_status = 'sent'")
	}
	if query.PendingSelection {
		parts = append(parts, " AND rcs.invitation_status = 'sent' AND fp.state = 'funded'")
	}
	if query.ReminderDue {
		parts = append(parts, " AND fp.state = 'funded' AND rcs.invitation_status = 'sent'")
	}
	if query.ReminderNotDue {
		parts = append(parts, " AND fp.state = 'funded' AND rcs.invitation_status = 'sent'")
	}
	return strings.Join(parts, ""), args
}

type commScan struct {
	campaignID, recipientID, companyID, companyName, campaignName, publicRef string
	name, email, phone                                                        string
	fpState                                                                   string
	invitationStatus                                                          string
	reminderCount                                                             int
	deadline                                                                  time.Time
}

func (s *Service) scanCommRows(ctx context.Context, query AdminCommQuery) ([]commScan, error) {
	where, args := commWhere(query)
	sql := `
		SELECT cp.campaign_id::text, cp.recipient_id::text, cp.company_id::text, co.display_name, c.name, c.public_ref,
		  r.name, lower(COALESCE(cc.email, r.email_normalized)), COALESCE(cc.phone, r.phone),
		  COALESCE(fp.state, 'unfunded'),
		  COALESCE(rcs.invitation_status, 'pending'), COALESCE(rcs.reminder_count, 0),
		  COALESCE(c.selection_deadline, '1970-01-01'::timestamptz)
	` + commEligibleFrom + where + `
		ORDER BY co.display_name, c.public_ref, r.name`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []commScan{}
	for rows.Next() {
		var row commScan
		if err := rows.Scan(&row.campaignID, &row.recipientID, &row.companyID, &row.companyName, &row.campaignName, &row.publicRef,
			&row.name, &row.email, &row.phone, &row.fpState, &row.invitationStatus, &row.reminderCount, &row.deadline); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Service) reminderWindows(ctx context.Context, campaignID, recipientID string) (map[int]struct{}, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT reminder_window_days FROM communication_events
		WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND kind='reminder' AND reminder_window_days IS NOT NULL
	`, campaignID, recipientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sent := map[int]struct{}{}
	for rows.Next() {
		var day int
		if err := rows.Scan(&day); err != nil {
			return nil, err
		}
		sent[day] = struct{}{}
	}
	return sent, rows.Err()
}

func (s *Service) enrichCommRow(ctx context.Context, query AdminCommQuery, row commScan) (AdminCommRow, bool, error) {
	now := s.nowUTC()
	deadline := row.deadline
	if deadline.Year() < 2000 {
		deadline = time.Time{}
	}
	sentWindows, err := s.reminderWindows(ctx, row.campaignID, row.recipientID)
	if err != nil {
		return AdminCommRow{}, false, err
	}
	inviteEligible := row.fpState == "funded"
	reminderEligible := inviteEligible && row.invitationStatus == "sent"
	selection := "pending"
	if row.fpState == "selected" {
		selection = "selected"
	} else if row.fpState != "funded" {
		selection = "ineligible"
	}
	suggested := 0
	reminderDue := false
	if reminderEligible && !deadline.IsZero() {
		suggested = SuggestedReminderDay(deadline, now, sentWindows)
		reminderDue = suggested > 0
	}
	if query.ReminderDue && !reminderDue {
		return AdminCommRow{}, false, nil
	}
	if query.ReminderNotDue && reminderDue {
		return AdminCommRow{}, false, nil
	}
	login := RecipientLoginURL(query.WebOrigin, row.publicRef)
	deadlineLabel := deadlineDisplay(deadline)
	inviteMsg := InvitationMessage(row.name, row.companyName, deadlineLabel, login)
	reminderMsg := ReminderMessage(row.name, deadlineLabel, login)
	out := AdminCommRow{
		CampaignID: row.campaignID, RecipientID: row.recipientID, CompanyID: row.companyID,
		CompanyName: row.companyName, CampaignName: row.campaignName, CampaignRef: row.publicRef,
		Name: row.name, Email: row.email, Phone: row.phone,
		SelectionStatus: selection, InvitationStatus: row.invitationStatus, ReminderCount: row.reminderCount,
		InviteEligible: inviteEligible, ReminderEligible: reminderEligible, SuggestedReminder: suggested,
		DeadlineLabel: deadlineLabel, LoginURL: login,
		InviteMessage: inviteMsg, ReminderMessage: reminderMsg,
	}
	if inviteEligible {
		out.WhatsAppInviteURL = WhatsAppURL(row.phone, inviteMsg)
	}
	if reminderEligible && selection != "selected" {
		out.WhatsAppReminderURL = WhatsAppURL(row.phone, reminderMsg)
	}
	return out, true, nil
}

// AdminCommunications lists recipient communication rows.
func (s *Service) AdminCommunications(ctx context.Context, query AdminCommQuery) (AdminCommPage, error) {
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 || query.PageSize > 100 {
		query.PageSize = 25
	}
	if query.InvitationStatus != "" && query.InvitationStatus != "pending" && query.InvitationStatus != "sent" {
		return AdminCommPage{}, invalid(map[string]string{"invitationStatus": "Choose pending or sent."})
	}
	rawRows, err := s.scanCommRows(ctx, query)
	if err != nil {
		return AdminCommPage{}, err
	}
	filtered := []AdminCommRow{}
	for _, row := range rawRows {
		enriched, keep, err := s.enrichCommRow(ctx, query, row)
		if err != nil {
			return AdminCommPage{}, err
		}
		if keep {
			filtered = append(filtered, enriched)
		}
	}
	total := len(filtered)
	start := (query.Page - 1) * query.PageSize
	if start > total {
		start = total
	}
	end := start + query.PageSize
	if end > total {
		end = total
	}
	page := AdminCommPage{
		Page: query.Page, PageSize: query.PageSize, Total: total,
		Items: filtered[start:end], Companies: []AdminFilter{}, Campaigns: []AdminFilter{},
	}
	companies, err := s.pool.Query(ctx, `
		SELECT DISTINCT co.id::text, co.display_name FROM campaigns c JOIN companies co ON co.id = c.company_id
		WHERE c.status IN ('live', 'selection_closed') ORDER BY co.display_name`)
	if err != nil {
		return AdminCommPage{}, err
	}
	defer companies.Close()
	for companies.Next() {
		var item AdminFilter
		if err := companies.Scan(&item.ID, &item.Label); err != nil {
			return AdminCommPage{}, err
		}
		page.Companies = append(page.Companies, item)
	}
	if err := companies.Err(); err != nil {
		return AdminCommPage{}, err
	}
	campaignSQL := `SELECT DISTINCT c.id::text, c.name || ' · ' || c.public_ref FROM campaigns c WHERE c.status IN ('live', 'selection_closed')`
	campaignArgs := []any{}
	if query.CompanyID != "" {
		campaignSQL += ` AND c.company_id = $1::uuid`
		campaignArgs = append(campaignArgs, query.CompanyID)
	}
	campaignSQL += ` ORDER BY 2`
	campaigns, err := s.pool.Query(ctx, campaignSQL, campaignArgs...)
	if err != nil {
		return AdminCommPage{}, err
	}
	defer campaigns.Close()
	for campaigns.Next() {
		var item AdminFilter
		if err := campaigns.Scan(&item.ID, &item.Label); err != nil {
			return AdminCommPage{}, err
		}
		page.Campaigns = append(page.Campaigns, item)
	}
	return page, campaigns.Err()
}

// AdminPendingRecipientsCSV exports not-yet-chosen funded recipients.
func (s *Service) AdminPendingRecipientsCSV(ctx context.Context, query AdminCommQuery) ([]byte, error) {
	query.PendingSelection = true
	rawRows, err := s.scanCommRows(ctx, query)
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write([]string{"Name", "Email", "Phone", "Campaign login link", "Selection status"})
	for _, row := range rawRows {
		enriched, keep, err := s.enrichCommRow(ctx, query, row)
		if err != nil {
			return nil, err
		}
		if !keep || enriched.SelectionStatus == "selected" {
			continue
		}
		_ = w.Write([]string{
			enriched.Name, enriched.Email, enriched.Phone, enriched.LoginURL, enriched.SelectionStatus,
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// MarkCommunication records a manual invitation or reminder send.
func (s *Service) MarkCommunication(ctx context.Context, operatorID, campaignID, recipientID string, in MarkCommunicationInput, requestID string) (MarkCommunicationResult, error) {
	kind := strings.TrimSpace(in.Kind)
	if kind != "invitation" && kind != "reminder" {
		return MarkCommunicationResult{}, invalid(map[string]string{"kind": "Choose invitation or reminder."})
	}
	idem := strings.TrimSpace(in.IdempotencyKey)
	if idem != "" {
		var existing string
		err := s.pool.QueryRow(ctx, `SELECT kind FROM communication_events WHERE idempotency_key=$1`, idem).Scan(&existing)
		if err == nil {
			state, err := s.loadCommState(ctx, campaignID, recipientID)
			if err != nil {
				return MarkCommunicationResult{}, err
			}
			return MarkCommunicationResult{InvitationStatus: state.invitationStatus, ReminderCount: state.reminderCount, Repeated: true}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return MarkCommunicationResult{}, err
		}
	}
	var companyID, fpState, invitationStatus string
	var deadline time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT cp.company_id::text, COALESCE(fp.state, ''), COALESCE(rcs.invitation_status, 'pending'),
		  COALESCE(c.selection_deadline, '1970-01-01'::timestamptz)
		FROM campaign_participants cp
		JOIN campaigns c ON c.id = cp.campaign_id
		LEFT JOIN funded_participations fp ON fp.campaign_id = cp.campaign_id AND fp.recipient_id = cp.recipient_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = cp.campaign_id AND cc.recipient_id = cp.recipient_id
		LEFT JOIN recipient_communication_state rcs ON rcs.campaign_id = cp.campaign_id AND rcs.recipient_id = cp.recipient_id
		WHERE cp.campaign_id=$1::uuid AND cp.recipient_id=$2::uuid AND cp.lifecycle='active'
		  AND c.status IN ('live', 'selection_closed')
		  AND fp.id IS NOT NULL AND fp.state NOT IN ('superseded', 'settled', 'expired')
		  AND (cc.recipient_id IS NULL OR cc.email_verified_at IS NOT NULL)
	`, campaignID, recipientID).Scan(&companyID, &fpState, &invitationStatus, &deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return MarkCommunicationResult{}, platform.ErrNotFound
	}
	if err != nil {
		return MarkCommunicationResult{}, err
	}
	if fpState != "funded" {
		return MarkCommunicationResult{}, fail(http.StatusConflict, "not_eligible", "This recipient is not eligible for that communication.")
	}
	window := in.ReminderWindowDays
	if kind == "invitation" {
		if invitationStatus == "sent" && idem == "" {
			return MarkCommunicationResult{}, fail(http.StatusConflict, "already_sent", "Invitation was already recorded as sent.")
		}
		window = 0
	} else {
		if invitationStatus != "sent" {
			return MarkCommunicationResult{}, fail(http.StatusConflict, "invite_pending", "Record the invitation before a reminder.")
		}
		if deadline.Year() >= 2000 {
			sent, err := s.reminderWindows(ctx, campaignID, recipientID)
			if err != nil {
				return MarkCommunicationResult{}, err
			}
			if window == 0 {
				window = SuggestedReminderDay(deadline, s.nowUTC(), sent)
			}
			if window != 1 && window != 3 && window != 7 {
				return MarkCommunicationResult{}, invalid(map[string]string{"reminderWindowDays": "Choose 7, 3 or 1 days."})
			}
			if _, ok := sent[window]; ok {
				return MarkCommunicationResult{}, fail(http.StatusConflict, "duplicate_reminder", "That reminder window was already recorded.")
			}
		}
	}
	var result MarkCommunicationResult
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO communication_events (campaign_id, recipient_id, company_id, kind, operator_id, reminder_window_days, idempotency_key)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5::uuid, NULLIF($6, 0), NULLIF($7, ''))
		`, campaignID, recipientID, companyID, kind, operatorID, window, idem); err != nil {
			return err
		}
		meta := map[string]any{"kind": kind, "recipientId": recipientID}
		if window > 0 {
			meta["reminderWindowDays"] = window
		}
		if err := s.audit(ctx, tx, operatorID, companyID, "communication.marked", "campaign", campaignID, meta); err != nil {
			return err
		}
		if kind == "invitation" {
			_, err = tx.Exec(ctx, `
				INSERT INTO recipient_communication_state (campaign_id, recipient_id, company_id, invitation_status, invitation_recorded_at, invitation_operator_id)
				VALUES ($1::uuid, $2::uuid, $3::uuid, 'sent', $4, $5::uuid)
				ON CONFLICT (campaign_id, recipient_id) DO UPDATE SET
				  invitation_status='sent', invitation_recorded_at=$4, invitation_operator_id=$5::uuid
			`, campaignID, recipientID, companyID, s.nowUTC(), operatorID)
			result.InvitationStatus = "sent"
		} else {
			err = tx.QueryRow(ctx, `
				INSERT INTO recipient_communication_state (campaign_id, recipient_id, company_id, reminder_count, last_reminder_recorded_at, last_reminder_operator_id)
				VALUES ($1::uuid, $2::uuid, $3::uuid, 1, $4, $5::uuid)
				ON CONFLICT (campaign_id, recipient_id) DO UPDATE SET
				  reminder_count = recipient_communication_state.reminder_count + 1,
				  last_reminder_recorded_at=$4, last_reminder_operator_id=$5::uuid
				RETURNING reminder_count, invitation_status
			`, campaignID, recipientID, companyID, s.nowUTC(), operatorID).Scan(&result.ReminderCount, &result.InvitationStatus)
		}
		return err
	})
	if err != nil {
		return MarkCommunicationResult{}, err
	}
	if result.InvitationStatus == "" {
		state, err := s.loadCommState(ctx, campaignID, recipientID)
		if err != nil {
			return MarkCommunicationResult{}, err
		}
		result.InvitationStatus = state.invitationStatus
		result.ReminderCount = state.reminderCount
	}
	_ = requestID
	if kind == "invitation" && result.ReminderCount == 0 {
		state, err := s.loadCommState(ctx, campaignID, recipientID)
		if err != nil {
			return MarkCommunicationResult{}, err
		}
		result.ReminderCount = state.reminderCount
	}
	return result, nil
}

type commState struct {
	invitationStatus string
	reminderCount    int
}

func (s *Service) loadCommState(ctx context.Context, campaignID, recipientID string) (commState, error) {
	var state commState
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(invitation_status, 'pending'), COALESCE(reminder_count, 0)
		FROM recipient_communication_state WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid
	`, campaignID, recipientID).Scan(&state.invitationStatus, &state.reminderCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return commState{invitationStatus: "pending"}, nil
	}
	return state, err
}