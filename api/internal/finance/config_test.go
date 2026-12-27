package finance

import "testing"

func TestPricingSafety(t *testing.T) {
	fixture := LocalFixturePricing()
	if _, err := fixture.commercial("production", "individual"); err == nil || err.Code != "pricing_configuration_required" {
		t.Fatalf("production fixture %#v", err)
	}
	if _, err := fixture.commercial("test", "individual"); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	rate := 0
	explicit := Pricing{Profile: "approved", Version: 1, Rounding: "half_up", TaxPolicy: "uniform", RateBps: &rate, IndividualPaise: &zero, DeliveryTaxable: true}
	if _, err := explicit.commercial("production", "individual"); err == nil || err.Code != "pricing_configuration_required" {
		t.Fatalf("silent zero %#v", err)
	}
	explicit.IndividualZero = true
	if amount, err := explicit.commercial("production", "individual"); err != nil || amount != 0 {
		t.Fatalf("explicit zero %d %v", amount, err)
	}
	missing := unconfiguredPricing()
	if _, err := missing.commercial("production", "individual"); err == nil || err.Code != "pricing_configuration_required" {
		t.Fatal(err)
	}
	mixed := fixture
	mixed.Profile = "approved"
	mixed.TaxPolicy = "product_rates"
	if _, err := mixed.commercial("production", "individual"); err == nil || err.Code != "mixed_product_gst_unresolved" {
		t.Fatalf("mixed %#v", err)
	}
	bad := 18000
	mixed.TaxPolicy = "uniform"
	mixed.RateBps = &bad
	if _, err := mixed.commercial("production", "individual"); err == nil || err.Code != "invalid_tax_rate" {
		t.Fatalf("rate %#v", err)
	}
}
