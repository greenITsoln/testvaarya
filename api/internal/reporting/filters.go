package reporting

import (
	"strconv"
	"strings"
	"time"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/platform"
)

func likeSafe(raw string) string {
	escaped := strings.ReplaceAll(strings.TrimSpace(raw), `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `%`, `\%`)
	escaped = strings.ReplaceAll(escaped, `_`, `\_`)
	return escaped
}

func uuidOK(value string) bool {
	value = strings.TrimSpace(value)
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
				return false
			}
		}
	}
	return true
}

type campaignFilter struct {
	where string
	args  []any
}

func buildCampaignFilter(companyID string, query ListQuery, now time.Time) (campaignFilter, error) {
	start, ok := campaign.PeriodStart(now, query.Period)
	if !ok {
		return campaignFilter{}, &platform.ValidationError{Fields: map[string]string{"period": "Choose a date period."}}
	}
	if query.Status != "" && !knownStatus(query.Status) {
		return campaignFilter{}, &platform.ValidationError{Fields: map[string]string{"status": "Choose a campaign status."}}
	}
	var occasion any
	if query.Occasion != "" {
		if !uuidOK(query.Occasion) {
			return campaignFilter{}, &platform.ValidationError{Fields: map[string]string{"occasionId": "Choose an occasion."}}
		}
		occasion = query.Occasion
	}
	where := `
		FROM campaigns c
		JOIN occasions o ON o.id = c.occasion_id
		WHERE c.company_id = $1::uuid
		  AND ($2 = '' OR c.name ILIKE '%' || $2 || '%' ESCAPE '\' OR c.public_ref ILIKE '%' || $2 || '%' ESCAPE '\')
		  AND ($3 = '' OR c.status = $3)
		  AND ($4::uuid IS NULL OR c.occasion_id = $4::uuid)
		  AND ($5::timestamptz IS NULL OR c.created_at >= $5)
	`
	args := []any{companyID, likeSafe(query.Q), query.Status, occasion, start}
	return campaignFilter{where: where, args: args}, nil
}

func knownStatus(status string) bool {
	switch status {
	case "draft", "awaiting_payment", "live", "closed", "cancelled", "archived":
		return true
	default:
		return false
	}
}

func pageBounds(page, size int) (int, int) {
	if page < 1 {
		page = 1
	}
	if size <= 0 || size > 50 {
		size = 20
	}
	return page, size
}

func limitOffset(args []any, page, pageSize int) ([]any, string) {
	offset := (page - 1) * pageSize
	args = append(args, pageSize, offset)
	return args, strconv.Itoa(len(args) - 1)
}