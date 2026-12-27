package finance

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pricingKey = "commercial_pricing"

// NoPlatformFee is the approved pricing sentence.
const NoPlatformFee = "No platform fee. You pay for the gifts, delivery and GST, all shown upfront in your quote."

// Supplier is the Varyaa identity printed on a quotation.
type Supplier struct {
	LegalName string `json:"legalName"`
	Address   string `json:"address"`
	GSTIN     string `json:"gstin"`
	PAN       string `json:"pan"`
}

// Pricing is the platform commercial configuration. Company users cannot edit it.
type Pricing struct {
	Profile         string   `json:"profile"`
	Version         int      `json:"version"`
	IndividualPaise *int64   `json:"individualPaise"`
	OfficePaise     *int64   `json:"officePaise"`
	IndividualZero  bool     `json:"individualZero"`
	OfficeZero      bool     `json:"officeZero"`
	TaxPolicy       string   `json:"taxPolicy"`
	RateBps         *int     `json:"rateBps"`
	DeliveryTaxable bool     `json:"deliveryTaxable"`
	Rounding        string   `json:"rounding"`
	Supplier        Supplier `json:"supplier"`
}

// LocalFixturePricing is an explicit fictional policy for local tests and demonstrations.
// It is not an approved commercial rate and must not be used in production.
func LocalFixturePricing() Pricing {
	individual := int64(100_000)
	office := int64(100_000)
	rate := 1800
	return Pricing{
		Profile:         "local_fixture",
		Version:         1,
		IndividualPaise: &individual,
		OfficePaise:     &office,
		TaxPolicy:       "uniform",
		RateBps:         &rate,
		DeliveryTaxable: true,
		Rounding:        "half_up",
		Supplier: Supplier{
			LegalName: "Varyaa Local Fixture Supplies",
			Address:   "1 Fixture Lane, Lucknow, Uttar Pradesh 226001",
			GSTIN:     "09AAAAA0000A1Z5",
			PAN:       "AAAAA0000A",
		},
	}
}

func unconfiguredPricing() Pricing {
	return Pricing{Profile: "unconfigured", Version: 1, TaxPolicy: "pending", Rounding: "half_up"}
}

func (p Pricing) commercial(appEnv, deliveryMode string) (int64, *Error) {
	if p.Profile == "local_fixture" && (appEnv == "production" || appEnv == "staging") {
		return 0, fail(422, "pricing_configuration_required", "Production cannot use demonstration delivery or tax fixtures.")
	}
	if p.Profile != "local_fixture" && p.Profile != "approved" {
		return 0, fail(422, "pricing_configuration_required", "Delivery and GST rules are not approved yet. This draft can still be reviewed.")
	}
	if p.Rounding != "half_up" {
		return 0, fail(422, "pricing_configuration_required", "The rounding policy is not configured.")
	}
	amount, explicit, ok := p.delivery(deliveryMode)
	if !ok || amount == nil || (*amount == 0 && !explicit) || (amount != nil && *amount < 0) {
		return 0, fail(422, "pricing_configuration_required", "Delivery charges are not configured for this delivery mode.")
	}
	switch p.TaxPolicy {
	case "uniform":
		if p.RateBps == nil || *p.RateBps < 0 || *p.RateBps > 10000 {
			return 0, fail(422, "invalid_tax_rate", "The configured GST rate is not valid.")
		}
	case "product_rates":
		return 0, fail(422, "mixed_product_gst_unresolved", "Recipients have not selected gifts, so mixed product GST cannot be calculated.")
	default:
		return 0, fail(422, "pricing_configuration_required", "GST rules are not approved yet. This draft can still be reviewed.")
	}
	return *amount, nil
}

func (p Pricing) delivery(mode string) (*int64, bool, bool) {
	if mode == "office" {
		return p.OfficePaise, p.OfficeZero, true
	}
	if mode == "individual" {
		return p.IndividualPaise, p.IndividualZero, true
	}
	return nil, false, false
}

func (p Pricing) disclosure() string {
	if p.Profile == "local_fixture" {
		return "Local test pricing only. Delivery and GST figures are fictional until the client and CA approve them."
	}
	return ""
}

func (p Pricing) taxLabel() string {
	if p.Profile == "local_fixture" {
		return "Illustrative test GST"
	}
	return "GST"
}

func validatePricing(p Pricing, appEnv string) *Error {
	if p.Version < 1 {
		return fail(422, "validation_failed", "Pricing version is required.")
	}
	switch p.Profile {
	case "unconfigured", "approved", "local_fixture":
	default:
		return fail(422, "validation_failed", "Unknown pricing profile.")
	}
	if p.Profile == "local_fixture" && (appEnv == "production" || appEnv == "staging") {
		return fail(422, "pricing_configuration_required", "Production cannot store demonstration pricing.")
	}
	if p.Rounding != "" && p.Rounding != "half_up" {
		return fail(422, "validation_failed", "Only half-up paise rounding is available.")
	}
	if p.Rounding == "" {
		p.Rounding = "half_up"
	}
	if p.RateBps != nil && (*p.RateBps < 0 || *p.RateBps > 10000) {
		return fail(422, "invalid_tax_rate", "The configured GST rate is not valid.")
	}
	if p.IndividualPaise != nil && *p.IndividualPaise < 0 || p.OfficePaise != nil && *p.OfficePaise < 0 {
		return fail(422, "validation_failed", "Delivery charges cannot be negative.")
	}
	return nil
}

// InstallLocalFixture stores the fictional local pricing policy. Production refuses it.
func InstallLocalFixture(ctx context.Context, pool *pgxpool.Pool, appEnv string) error {
	if appEnv == "production" {
		return errors.New("refusing demonstration pricing in production")
	}
	if pool == nil {
		return errors.New("database is required")
	}
	raw, err := json.Marshal(LocalFixturePricing())
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO platform_settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
	`, pricingKey, raw)
	return err
}

func (s *Service) loadPricing(ctx context.Context, q rowQuery) (Pricing, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key = $1`, pricingKey).Scan(&raw)
	if err != nil {
		if err == pgx.ErrNoRows {
			return unconfiguredPricing(), nil
		}
		return Pricing{}, err
	}
	var stored Pricing
	if err := json.Unmarshal(raw, &stored); err != nil {
		return unconfiguredPricing(), nil
	}
	if stored.Profile == "" {
		stored.Profile = "unconfigured"
	}
	if stored.Rounding == "" {
		stored.Rounding = "half_up"
	}
	return stored, nil
}
