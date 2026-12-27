package campaign

import (
	"context"
	"strings"
)

type resolvedRow struct {
	recipientID string
	name        string
	email       string
	group       string
	department  string
	active      bool
	resolved    ResolvedBudget
	override    bool
}

func (s *Service) resolvedRows(ctx context.Context, q rowQuery, companyID, campaignID string) ([]resolvedRow, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id::text, r.name, r.email, r.budget_group, r.department, r.active,
		  COALESCE(r.band_id::text, ''), COALESCE(rb.label, ''), COALESCE(rb.amount_paise, 0), COALESCE(rb.active, false),
		  COALESCE(p.override_band_id::text, ''), COALESCE(ob.label, ''), COALESCE(ob.amount_paise, 0), COALESCE(ob.active, false),
		  COALESCE(gb.band_id::text, ''), COALESCE(gbb.label, ''), COALESCE(gbb.amount_paise, 0), COALESCE(gbb.active, false),
		  COALESCE(c.default_band_id::text, ''), COALESCE(db.label, ''), COALESCE(db.amount_paise, 0), COALESCE(db.active, false),
		  c.exclude_imported_defaults
		FROM campaign_participants p
		JOIN campaigns c ON c.id = p.campaign_id
		JOIN recipients r ON r.id = p.recipient_id AND r.company_id = p.company_id
		LEFT JOIN budget_bands rb ON rb.id = r.band_id
		LEFT JOIN budget_bands ob ON ob.id = p.override_band_id
		LEFT JOIN campaign_group_budgets gb ON gb.campaign_id = c.id AND gb.group_normalized = r.budget_group_normalized
		LEFT JOIN budget_bands gbb ON gbb.id = gb.band_id
		LEFT JOIN budget_bands db ON db.id = c.default_band_id
		WHERE p.campaign_id = $1::uuid AND p.company_id = $2::uuid AND p.lifecycle = 'active'
		ORDER BY r.name, r.email
	`, campaignID, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []resolvedRow
	for rows.Next() {
		var item resolvedRow
		var imported, override, group, campaign Band
		var exclude bool
		if err := rows.Scan(
			&item.recipientID, &item.name, &item.email, &item.group, &item.department, &item.active,
			&imported.ID, &imported.Label, &imported.Amount, &imported.Active,
			&override.ID, &override.Label, &override.Amount, &override.Active,
			&group.ID, &group.Label, &group.Amount, &group.Active,
			&campaign.ID, &campaign.Label, &campaign.Amount, &campaign.Active,
			&exclude,
		); err != nil {
			return nil, err
		}
		src := Sources{ExcludeImported: exclude}
		if override.ID != "" {
			src.Override = &override
			item.override = true
		}
		if imported.ID != "" {
			src.Imported = &imported
		}
		if group.ID != "" {
			src.Group = &group
		}
		if campaign.ID != "" {
			src.Campaign = &campaign
		}
		item.resolved = Resolve(src)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) summarize(ctx context.Context, q rowQuery, companyID, campaignID string) (BudgetSummary, error) {
	rows, err := s.resolvedRows(ctx, q, companyID, campaignID)
	if err != nil {
		return BudgetSummary{}, err
	}
	summary := BudgetSummary{Authoritative: true, Label: "Draft gift subtotal", Groups: []GroupTotal{}, Bands: []BandTotal{}}
	groups := map[string]*GroupTotal{}
	bands := map[string]*BandTotal{}
	groupOrder := []string{}
	bandOrder := []string{}
	for _, row := range rows {
		summary.RecipientCount++
		if row.override {
			summary.OverrideCount++
		}
		if !row.active || !row.resolved.OK {
			summary.MissingCount++
			continue
		}
		summary.AssignedCount++
		summary.GiftSubtotalPaise += row.resolved.Band.Amount
		key := strings.ToLower(strings.TrimSpace(row.group))
		group, ok := groups[key]
		if !ok {
			group = &GroupTotal{BudgetGroup: row.group}
			groups[key] = group
			groupOrder = append(groupOrder, key)
		}
		group.RecipientCount++
		group.TotalPaise += row.resolved.Band.Amount
		if row.resolved.Source == "group" {
			group.BandLabel = row.resolved.Band.Label
		}
		band, ok := bands[row.resolved.Band.ID]
		if !ok {
			band = &BandTotal{BandID: row.resolved.Band.ID, Label: row.resolved.Band.Label}
			bands[row.resolved.Band.ID] = band
			bandOrder = append(bandOrder, row.resolved.Band.ID)
		}
		band.RecipientCount++
		band.TotalPaise += row.resolved.Band.Amount
	}
	for _, key := range groupOrder {
		summary.Groups = append(summary.Groups, *groups[key])
	}
	for _, id := range bandOrder {
		summary.Bands = append(summary.Bands, *bands[id])
	}
	return summary, nil
}

func (s *Service) BudgetSummary(ctx context.Context, userID, companyID, campaignID string) (BudgetSummary, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return BudgetSummary{}, err
	}
	if _, err := s.load(ctx, s.pool, companyID, campaignID); err != nil {
		return BudgetSummary{}, err
	}
	return s.summarize(ctx, s.pool, companyID, campaignID)
}

func (s *Service) Participants(ctx context.Context, userID, companyID, campaignID string, page, size int) (ParticipantPage, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return ParticipantPage{}, err
	}
	if _, err := s.load(ctx, s.pool, companyID, campaignID); err != nil {
		return ParticipantPage{}, err
	}
	rows, err := s.resolvedRows(ctx, s.pool, companyID, campaignID)
	if err != nil {
		return ParticipantPage{}, err
	}
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	out := ParticipantPage{Page: page, PageSize: size, Total: len(rows), Items: []Participant{}, SelectedIDs: []string{}}
	for _, row := range rows {
		out.SelectedIDs = append(out.SelectedIDs, row.recipientID)
	}
	start := (page - 1) * size
	if start > len(rows) {
		start = len(rows)
	}
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	for _, row := range rows[start:end] {
		item := Participant{
			RecipientID: row.recipientID, Name: row.name, Email: row.email,
			BudgetGroup: row.group, Department: row.department, Active: row.active, Override: row.override,
		}
		if row.resolved.OK {
			item.BandID = row.resolved.Band.ID
			item.BandLabel = row.resolved.Band.Label
			item.AmountPaise = row.resolved.Band.Amount
			item.Source = row.resolved.Source
		} else if row.resolved.Source != "" {
			item.Source = row.resolved.Source
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
