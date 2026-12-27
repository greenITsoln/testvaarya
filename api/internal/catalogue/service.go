package catalogue

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

var pinFormat = regexp.MustCompile(`^[0-9]{6}$`)

// Service is the catalogue, settings, enquiry and alert use cases.
// StockHook runs inside the availability transaction after a product becomes unselectable.
type StockHook func(ctx context.Context, tx pgx.Tx, productID string) error

type Service struct {
	pool      *pgxpool.Pool
	files     files.Store
	now       func() time.Time
	stockHook StockHook
}

// SetStockHook reports confirmed gifts when a product is marked unavailable.
func (s *Service) SetStockHook(hook StockHook) { s.stockHook = hook }

func New(pool *pgxpool.Pool, blobs files.Store) *Service {
	return &Service{pool: pool, files: blobs, now: time.Now}
}

type PublicProduct struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	BandLabel   string   `json:"bandLabel"`
	Occasions   []string `json:"occasions"`
	Variants    []string `json:"variants"`
	Bundle      []string `json:"bundle"`
	InStock     bool     `json:"inStock"`
	Fulfilment  string   `json:"fulfilment"`
	ImageIDs    []string `json:"imageIds"`
}

type HRProduct struct {
	PublicProduct
	CampaignPricePaise int64 `json:"campaignPricePaise"`
}

type AdminProduct struct {
	HRProduct
	SKU                  string `json:"sku"`
	Active               bool   `json:"active"`
	VendorName           string `json:"vendorName"`
	VendorSKU            string `json:"vendorSku"`
	ProcurementCostPaise *int64 `json:"procurementCostPaise"`
	GSTRateBps           *int   `json:"gstRateBps"`
	HSN                  string `json:"hsn"`
	InternalNotes        string `json:"internalNotes"`
	UpdatedAt            string `json:"updatedAt"`
}

type ProductInput struct {
	SKU                  string         `json:"sku"`
	Name                 string         `json:"name"`
	Description          string         `json:"description"`
	Category             string         `json:"category"`
	BandID               string         `json:"bandId"`
	OccasionIDs          []string       `json:"occasionIds"`
	Bundle               []string       `json:"bundle"`
	Fulfilment           string         `json:"fulfilment"`
	CampaignPricePaise   int64          `json:"campaignPricePaise"`
	VendorName           string         `json:"vendorName"`
	VendorSKU            string         `json:"vendorSku"`
	ProcurementCostPaise *int64         `json:"procurementCostPaise"`
	GSTRateBps           *int           `json:"gstRateBps"`
	HSN                  string         `json:"hsn"`
	InternalNotes        string         `json:"internalNotes"`
	Variants             []VariantInput `json:"variants"`
}

type VariantInput struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type Band struct {
	ID                 string `json:"id"`
	Label              string `json:"label"`
	AmountPaise        int64  `json:"amountPaise"`
	Active             bool   `json:"active"`
	AvailableGiftCount int    `json:"availableGiftCount"`
	BelowMinimum       bool   `json:"belowMinimum"`
}

type Occasion struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Active              bool   `json:"active"`
	CutoffOn            string `json:"cutoffOn"`
	DefaultCampaignName string `json:"defaultCampaignName"`
	Greeting            string `json:"greeting"`
}

type Pin struct {
	PIN      string `json:"pin"`
	Locality string `json:"locality"`
	Active   bool   `json:"active"`
}

type Enquiry struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	WorkEmail     string   `json:"workEmail"`
	Phone         string   `json:"phone"`
	Company       string   `json:"company"`
	EmployeeRange string   `json:"employeeRange"`
	Interests     []string `json:"interests"`
	LaunchTiming  string   `json:"launchTiming"`
	City          string   `json:"city"`
	BudgetNote    string   `json:"budgetNote"`
	Status        string   `json:"status"`
	InternalNotes string   `json:"internalNotes,omitempty"`
	CreatedAt     string   `json:"createdAt"`
}

type Alert struct {
	ID        string `json:"id"`
	EventType string `json:"eventType"`
	Summary   string `json:"summary"`
	Href      string `json:"href"`
	CreatedAt string `json:"createdAt"`
	Read      bool   `json:"read"`
}

func (s *Service) PublicList(ctx context.Context, query, category, occasion, band string, limit, offset int) ([]PublicProduct, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, publicSelect()+`
		WHERE p.active = true
		  AND ($1 = '' OR p.name ILIKE '%' || $1 || '%' OR p.description ILIKE '%' || $1 || '%')
		  AND ($2 = '' OR c.name = $2)
		  AND ($3 = '' OR EXISTS (
		    SELECT 1 FROM product_occasions po JOIN occasions o ON o.id = po.occasion_id
		    WHERE po.product_id = p.id AND o.name = $3))
		  AND ($4 = '' OR b.label = $4)
		ORDER BY p.updated_at DESC
		LIMIT $5 OFFSET $6
	`, query, category, occasion, band, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPublic(rows)
}

func (s *Service) PublicOne(ctx context.Context, slug string) (PublicProduct, error) {
	rows, err := s.pool.Query(ctx, publicSelect()+` WHERE p.active = true AND p.slug = $1`, slug)
	if err != nil {
		return PublicProduct{}, err
	}
	defer rows.Close()
	items, err := scanPublic(rows)
	if err != nil || len(items) == 0 {
		if err == nil {
			return PublicProduct{}, platform.ErrNotFound
		}
		return PublicProduct{}, err
	}
	return items[0], nil
}

func (s *Service) HRListFor(ctx context.Context, userID string) ([]HRProduct, error) {
	var ok bool
	if err := s.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM memberships
			WHERE user_id = $1::uuid AND status = 'active' AND role IN ('owner', 'hr_manager', 'viewer')
		)
	`, userID).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, platform.ErrForbidden
	}
	return s.HRList(ctx)
}

func (s *Service) HRList(ctx context.Context) ([]HRProduct, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, p.slug, p.name, p.description, COALESCE(c.name, ''), COALESCE(b.label, ''),
		  COALESCE((SELECT array_agg(o.name) FROM product_occasions po JOIN occasions o ON o.id = po.occasion_id WHERE po.product_id = p.id), '{}'),
		  COALESCE((SELECT array_agg(v.option_name || ': ' || v.option_value) FROM product_variants v WHERE v.product_id = p.id), '{}'),
		  p.bundle_contents, p.in_stock, p.fulfilment,
		  COALESCE((SELECT array_agg(i.id::text ORDER BY i.sort_order) FROM product_images i WHERE i.product_id = p.id), '{}'),
		  COALESCE(p.campaign_price_paise, 0)
		FROM products p
		LEFT JOIN catalogue_categories c ON c.id = p.category_id
		LEFT JOIN budget_bands b ON b.id = p.band_id
		WHERE p.active = true ORDER BY p.name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HRProduct
	for rows.Next() {
		item, price, err := scanHR(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, HRProduct{PublicProduct: item, CampaignPricePaise: price})
	}
	if out == nil {
		out = []HRProduct{}
	}
	return out, rows.Err()
}

func (s *Service) CreateProduct(ctx context.Context, actor, requestID string, in ProductInput) (string, error) {
	if err := validateProduct(in); err != nil {
		return "", err
	}
	var id string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		supplierID, err := ensureSupplier(ctx, tx, in.VendorName)
		if err != nil {
			return err
		}
		categoryID, err := ensureCategory(ctx, tx, in.Category)
		if err != nil {
			return err
		}
		slug := slugify(in.Name)
		err = tx.QueryRow(ctx, `
			INSERT INTO products (sku, slug, name, description, category_id, band_id, supplier_id, vendor_sku,
				procurement_cost_paise, campaign_price_paise, gst_rate_bps, hsn, internal_notes, fulfilment, bundle_contents)
			VALUES ($1,$2,$3,$4,$5,$6::uuid,$7,$8,$9,$10,$11,$12,$13,$14,$15)
			RETURNING id::text
		`, in.SKU, slug, in.Name, in.Description, categoryID, in.BandID, supplierID, in.VendorSKU, in.ProcurementCostPaise, in.CampaignPricePaise, in.GSTRateBps, in.HSN, in.InternalNotes, in.Fulfilment, in.Bundle).Scan(&id)
		if err != nil {
			return mapErr(err)
		}
		if err := replaceChildren(ctx, tx, id, in); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "catalogue.product_create", id, requestID, map[string]any{"sku": in.SKU})
	})
	return id, err
}

func (s *Service) UpdateProduct(ctx context.Context, actor, id, requestID string, in ProductInput) error {
	if err := validateProduct(in); err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE products SET name=$2, description=$3, campaign_price_paise=$4, vendor_sku=$5,
				procurement_cost_paise=$6, gst_rate_bps=$7, hsn=$8, internal_notes=$9, fulfilment=$10, bundle_contents=$11
			WHERE id=$1::uuid
		`, id, in.Name, in.Description, in.CampaignPricePaise, in.VendorSKU, in.ProcurementCostPaise, in.GSTRateBps, in.HSN, in.InternalNotes, in.Fulfilment, in.Bundle)
		if err != nil {
			return mapErr(err)
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		return audit(ctx, tx, actor, "catalogue.product_update", id, requestID, map[string]any{"pricePaise": in.CampaignPricePaise})
	})
}

func (s *Service) SetAvailability(ctx context.Context, actor, id, requestID string, inStock, active bool) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE products SET in_stock=$2, active=$3 WHERE id=$1::uuid`, id, inStock, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		if (!inStock || !active) && s.stockHook != nil {
			if err := s.stockHook(ctx, tx, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, "catalogue.availability", id, requestID, map[string]any{"inStock": inStock, "active": active})
	})
}

func (s *Service) AddVariant(ctx context.Context, productID, name, value string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO product_variants (product_id, option_name, option_value) VALUES ($1::uuid, $2, $3)
	`, productID, strings.TrimSpace(name), strings.TrimSpace(value))
	return mapErr(err)
}

func (s *Service) SaveImage(ctx context.Context, actor, productID, requestID, declared string, body []byte, primary bool) (string, error) {
	if len(body) == 0 || len(body) > 2_000_000 {
		return "", errFile
	}
	kind, ok := files.Sniff(body)
	if !ok {
		return "", errFile
	}
	if declared != "" && !strings.EqualFold(strings.Split(declared, ";")[0], kind) {
		return "", errMismatch
	}
	key, err := randomKey()
	if err != nil {
		return "", err
	}
	if err := s.files.Put(ctx, key, body); err != nil {
		return "", err
	}
	var id string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if primary {
			_, _ = tx.Exec(ctx, `UPDATE product_images SET is_primary = false WHERE product_id = $1::uuid`, productID)
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO product_images (product_id, storage_key, content_type, byte_size, is_primary, sort_order)
			VALUES ($1::uuid, $2, $3, $4, $5, (SELECT COALESCE(max(sort_order),0)+1 FROM product_images WHERE product_id=$1::uuid))
			RETURNING id::text
		`, productID, key, kind, len(body), primary).Scan(&id)
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "catalogue.image", id, requestID, map[string]any{"contentType": kind})
	})
	if err != nil {
		_ = s.files.Delete(ctx, key)
		return "", err
	}
	return id, nil
}

func (s *Service) OpenPublicImage(ctx context.Context, imageID string) (string, []byte, error) {
	var key, content string
	err := s.pool.QueryRow(ctx, `SELECT storage_key, content_type FROM product_images WHERE id=$1::uuid`, imageID).Scan(&key, &content)
	if err != nil {
		return "", nil, mapErr(err)
	}
	body, err := s.files.Open(ctx, key)
	return content, body, err
}

func (s *Service) Bands(ctx context.Context) ([]Band, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.id::text, b.label, b.amount_paise, b.active,
		  (SELECT count(*) FROM products p WHERE p.band_id = b.id AND p.active AND p.in_stock)
		FROM budget_bands b ORDER BY b.amount_paise
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Band
	for rows.Next() {
		var band Band
		if err := rows.Scan(&band.ID, &band.Label, &band.AmountPaise, &band.Active, &band.AvailableGiftCount); err != nil {
			return nil, err
		}
		band.BelowMinimum = band.Active && band.AvailableGiftCount < 2
		out = append(out, band)
	}
	if out == nil {
		out = []Band{}
	}
	return out, rows.Err()
}

func (s *Service) CreateBand(ctx context.Context, actor, requestID, label string, amount int64) (string, error) {
	if amount <= 0 || strings.TrimSpace(label) == "" {
		return "", &platform.ValidationError{Fields: map[string]string{"amountPaise": "Enter a positive amount in paise."}}
	}
	var id string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO budget_bands (label, amount_paise) VALUES ($1, $2) RETURNING id::text`, strings.TrimSpace(label), amount).Scan(&id)
		if err != nil {
			return mapErr(err)
		}
		return audit(ctx, tx, actor, "catalogue.band", id, requestID, map[string]any{"amountPaise": amount})
	})
	return id, err
}

func (s *Service) CreateOccasion(ctx context.Context, actor, requestID string, item Occasion) (string, error) {
	if strings.TrimSpace(item.Name) == "" {
		return "", &platform.ValidationError{Fields: map[string]string{"name": "Enter an occasion name."}}
	}
	var id string
	var cutoff any
	if item.CutoffOn != "" {
		cutoff = item.CutoffOn
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO occasions (name, active, cutoff_on, default_campaign_name, greeting)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text
		`, strings.TrimSpace(item.Name), item.Active, cutoff, item.DefaultCampaignName, item.Greeting).Scan(&id)
		if err != nil {
			return mapErr(err)
		}
		return audit(ctx, tx, actor, "catalogue.occasion", id, requestID, map[string]any{"name": item.Name})
	})
	return id, err
}

func (s *Service) Occasions(ctx context.Context) ([]Occasion, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, name, active, COALESCE(cutoff_on::text, ''), default_campaign_name, greeting FROM occasions ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Occasion
	for rows.Next() {
		var item Occasion
		if err := rows.Scan(&item.ID, &item.Name, &item.Active, &item.CutoffOn, &item.DefaultCampaignName, &item.Greeting); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if out == nil {
		out = []Occasion{}
	}
	return out, rows.Err()
}

func (s *Service) AddPin(ctx context.Context, actor, requestID, pin, locality string) error {
	pin = strings.TrimSpace(pin)
	if !pinFormat.MatchString(pin) || strings.TrimSpace(locality) == "" {
		return &platform.ValidationError{Fields: map[string]string{"pin": "Enter a six-digit PIN and a locality."}}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO service_pins (pin, locality) VALUES ($1, $2)`, pin, strings.TrimSpace(locality))
		if err != nil {
			return mapErr(err)
		}
		return audit(ctx, tx, actor, "catalogue.pin", pin, requestID, map[string]any{"locality": locality})
	})
}

func (s *Service) SetPinActive(ctx context.Context, actor, pin, requestID string, active bool) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE service_pins SET active=$2 WHERE pin=$1`, pin, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		return audit(ctx, tx, actor, "catalogue.pin", pin, requestID, map[string]any{"active": active})
	})
}

func (s *Service) Pins(ctx context.Context, query string, activeOnly bool) ([]Pin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT pin, locality, active FROM service_pins
		WHERE ($1 = '' OR pin ILIKE '%' || $1 || '%' OR locality ILIKE '%' || $1 || '%')
		  AND ($2 = false OR active = true)
		ORDER BY pin
	`, strings.TrimSpace(query), activeOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pin
	for rows.Next() {
		var pin Pin
		if err := rows.Scan(&pin.PIN, &pin.Locality, &pin.Active); err != nil {
			return nil, err
		}
		out = append(out, pin)
	}
	if out == nil {
		out = []Pin{}
	}
	return out, rows.Err()
}

func (s *Service) Settings(ctx context.Context) (map[string]any, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = 'gst'`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Service) UpdateSettings(ctx context.Context, actor, requestID string, value map[string]any) error {
	if _, ok := value["rateBps"]; ok {
		if value["rateBps"] != nil {
			return &platform.ValidationError{Fields: map[string]string{"rateBps": "A GST rate cannot be saved until the client and CA approve it."}}
		}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO platform_settings (key, value) VALUES ('gst', $1::jsonb)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
		`, raw)
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "catalogue.settings", "gst", requestID, map[string]any{"pending": true})
	})
}

func (s *Service) SubmitEnquiry(ctx context.Context, in Enquiry, ip string) (string, error) {
	if err := validateEnquiry(in); err != nil {
		return "", err
	}
	var recent int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM enquiries WHERE client_ip=$1 AND created_at > now() - interval '1 hour'`, ip).Scan(&recent)
	if recent >= 5 {
		return "", errRate
	}
	fingerprint := hash(strings.ToLower(in.WorkEmail) + "|" + strings.ToLower(in.Company))
	var existing string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text FROM enquiries WHERE fingerprint=$1 AND created_at > now() - interval '24 hours' ORDER BY created_at DESC LIMIT 1
	`, fingerprint).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	interests, _ := json.Marshal(in.Interests)
	err = s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO enquiries (name, work_email, phone, company, employee_range, interests, launch_timing, city, budget_note, fingerprint, client_ip)
			VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$10,$11) RETURNING id::text
		`, in.Name, in.WorkEmail, in.Phone, in.Company, in.EmployeeRange, interests, in.LaunchTiming, in.City, in.BudgetNote, fingerprint, ip).Scan(&existing)
		if err != nil {
			return err
		}
		return s.recordAlert(ctx, tx, "enquiry.created", "enquiry", existing, "New enquiry from "+in.Company, "/internal/admin/enquiries")
	})
	return existing, err
}

func (s *Service) Enquiries(ctx context.Context) ([]Enquiry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, work_email, phone, company, employee_range, interests, launch_timing, city, budget_note, status, internal_notes, created_at::text
		FROM enquiries ORDER BY created_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Enquiry
	for rows.Next() {
		var item Enquiry
		var raw []byte
		if err := rows.Scan(&item.ID, &item.Name, &item.WorkEmail, &item.Phone, &item.Company, &item.EmployeeRange, &raw, &item.LaunchTiming, &item.City, &item.BudgetNote, &item.Status, &item.InternalNotes, &item.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &item.Interests)
		out = append(out, item)
	}
	if out == nil {
		out = []Enquiry{}
	}
	return out, rows.Err()
}

func (s *Service) UpdateEnquiry(ctx context.Context, actor, id, status, notes, requestID string) error {
	switch status {
	case "new", "in_progress", "closed":
	default:
		return &platform.ValidationError{Fields: map[string]string{"status": "Choose a follow-up status."}}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE enquiries SET status=$2, internal_notes=$3 WHERE id=$1::uuid`, id, status, notes)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return platform.ErrNotFound
		}
		return audit(ctx, tx, actor, "enquiry.follow_up", id, requestID, map[string]any{"status": status})
	})
}

func (s *Service) Alerts(ctx context.Context) ([]Alert, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, event_type, summary, href, created_at::text, read_at IS NOT NULL
		FROM dashboard_alerts WHERE audience = 'admin' ORDER BY created_at DESC LIMIT 50
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var alert Alert
		if err := rows.Scan(&alert.ID, &alert.EventType, &alert.Summary, &alert.Href, &alert.CreatedAt, &alert.Read); err != nil {
			return nil, err
		}
		out = append(out, alert)
	}
	if out == nil {
		out = []Alert{}
	}
	return out, rows.Err()
}

func (s *Service) ReadAlert(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE dashboard_alerts SET read_at = COALESCE(read_at, now()) WHERE id=$1::uuid`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return platform.ErrNotFound
	}
	return nil
}

// RecordAlert is the boundary later phases use for campaign, payment and issue events.
func (s *Service) RecordAlert(ctx context.Context, eventType, entityID, summary, href string) error {
	switch eventType {
	case "enquiry.created", "campaign.submitted", "payment.confirmed", "issue.opened":
	default:
		return platform.ErrInvalid
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		return s.recordAlert(ctx, tx, eventType, strings.TrimSuffix(eventType, ".created"), entityID, summary, href)
	})
}

func (s *Service) recordAlert(ctx context.Context, tx pgx.Tx, eventType, entityType, entityID, summary, href string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, eventType, entityType, entityID, summary, href)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO outbox (event_type, payload) VALUES ($1, $2::jsonb)
	`, eventType, `{"entityId":"`+entityID+`"}`)
	return err
}

func publicSelect() string {
	return `
		SELECT p.id::text, p.slug, p.name, p.description, COALESCE(c.name, ''), COALESCE(b.label, ''),
		  COALESCE((SELECT array_agg(o.name) FROM product_occasions po JOIN occasions o ON o.id = po.occasion_id WHERE po.product_id = p.id), '{}'),
		  COALESCE((SELECT array_agg(v.option_name || ': ' || v.option_value) FROM product_variants v WHERE v.product_id = p.id), '{}'),
		  p.bundle_contents, p.in_stock, p.fulfilment,
		  COALESCE((SELECT array_agg(i.id::text ORDER BY i.sort_order) FROM product_images i WHERE i.product_id = p.id), '{}')
		FROM products p
		LEFT JOIN catalogue_categories c ON c.id = p.category_id
		LEFT JOIN budget_bands b ON b.id = p.band_id
	`
}

func scanPublic(rows pgx.Rows) ([]PublicProduct, error) {
	var out []PublicProduct
	for rows.Next() {
		var item PublicProduct
		if err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.Description, &item.Category, &item.BandLabel, &item.Occasions, &item.Variants, &item.Bundle, &item.InStock, &item.Fulfilment, &item.ImageIDs); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if out == nil {
		out = []PublicProduct{}
	}
	return out, rows.Err()
}

func scanHR(rows pgx.Rows) (PublicProduct, int64, error) {
	var item PublicProduct
	var price int64
	err := rows.Scan(&item.ID, &item.Slug, &item.Name, &item.Description, &item.Category, &item.BandLabel, &item.Occasions, &item.Variants, &item.Bundle, &item.InStock, &item.Fulfilment, &item.ImageIDs, &price)
	return item, price, err
}

func validateProduct(in ProductInput) error {
	fields := map[string]string{}
	if strings.TrimSpace(in.SKU) == "" {
		fields["sku"] = "Enter a SKU."
	}
	if strings.TrimSpace(in.Name) == "" {
		fields["name"] = "Enter a product name."
	}
	if in.CampaignPricePaise <= 0 {
		fields["campaignPricePaise"] = "Enter a positive approved price in paise."
	}
	if in.ProcurementCostPaise != nil && *in.ProcurementCostPaise < 0 {
		fields["procurementCostPaise"] = "Procurement cost cannot be negative."
	}
	if in.Fulfilment != "physical" && in.Fulfilment != "digital" {
		fields["fulfilment"] = "Choose physical or digital fulfilment."
	}
	if len(fields) > 0 {
		return &platform.ValidationError{Fields: fields}
	}
	return nil
}

func validateEnquiry(in Enquiry) error {
	fields := map[string]string{}
	if strings.TrimSpace(in.Name) == "" {
		fields["name"] = "Enter your name."
	}
	if !strings.Contains(in.WorkEmail, "@") {
		fields["workEmail"] = "Enter a work email."
	}
	if len(strings.TrimSpace(in.Phone)) < 8 {
		fields["phone"] = "Enter a phone number."
	}
	if strings.TrimSpace(in.Company) == "" {
		fields["company"] = "Enter your company."
	}
	if in.EmployeeRange == "" || in.LaunchTiming == "" || len(in.Interests) == 0 {
		fields["interests"] = "Choose an employee range, a launch time and at least one interest."
	}
	if len(fields) > 0 {
		return &platform.ValidationError{Fields: fields}
	}
	return nil
}

func replaceChildren(ctx context.Context, tx pgx.Tx, productID string, in ProductInput) error {
	for _, id := range in.OccasionIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO product_occasions (product_id, occasion_id) VALUES ($1::uuid, $2::uuid)`, productID, id); err != nil {
			return err
		}
	}
	seen := map[string]struct{}{}
	for _, variant := range in.Variants {
		key := variant.Name + "=" + variant.Value
		if _, ok := seen[key]; ok {
			return platform.ErrConflict
		}
		seen[key] = struct{}{}
		if _, err := tx.Exec(ctx, `INSERT INTO product_variants (product_id, option_name, option_value) VALUES ($1::uuid, $2, $3)`, productID, variant.Name, variant.Value); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

func ensureSupplier(ctx context.Context, tx pgx.Tx, name string) (any, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM suppliers WHERE name=$1`, name).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `INSERT INTO suppliers (name) VALUES ($1) RETURNING id::text`, name).Scan(&id)
	}
	return id, err
}

func ensureCategory(ctx context.Context, tx pgx.Tx, name string) (any, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	var id string
	_, err := tx.Exec(ctx, `INSERT INTO catalogue_categories (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, name)
	if err != nil {
		return nil, err
	}
	err = tx.QueryRow(ctx, `SELECT id::text FROM catalogue_categories WHERE name=$1`, name).Scan(&id)
	return id, err
}

func audit(ctx context.Context, tx pgx.Tx, actor, action, entity, requestID string, metadata map[string]any) error {
	raw, _ := json.Marshal(platform.Metadata(metadata))
	if requestID == "" {
		requestID = "catalogue"
	}
	var actorID any
	if actor != "" {
		actorID = actor
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2, 'catalogue', $3, $4, $5::jsonb)
	`, actorID, action, entity, requestID, raw)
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

func slugify(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func randomKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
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
	errFile     = errors.New("file")
	errMismatch = errors.New("mismatch")
	errRate     = errors.New("rate")
)

// ErrFile, ErrMismatch and ErrRate are safe catalogue failures.
var (
	ErrFile     = errFile
	ErrMismatch = errMismatch
	ErrRate     = errRate
)
