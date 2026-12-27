package catalogue

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Seed inserts fictional local catalogue fixtures. It skips records that already exist and refuses production.
func Seed(ctx context.Context, pool *pgxpool.Pool, appEnv string) error {
	if appEnv == "production" {
		return fmt.Errorf("catalogue seed is refused in production")
	}
	svc := New(pool, nil)
	bands := []struct {
		label  string
		amount int64
	}{
		{"INR 1500", 150000},
		{"INR 2500", 250000},
		{"INR 5000", 500000},
		{"INR 10000", 1000000},
	}
	bandIDs := map[int64]string{}
	for _, band := range bands {
		var id string
		err := pool.QueryRow(ctx, `SELECT id::text FROM budget_bands WHERE amount_paise=$1 AND active`, band.amount).Scan(&id)
		if err != nil {
			id, err = svc.CreateBand(ctx, "", "seed", band.label, band.amount)
			if err != nil {
				return err
			}
		}
		bandIDs[band.amount] = id
	}
	occasions := []string{"Employee Appreciation", "Diwali", "Christmas", "New Year", "Work Anniversary", "Employee Onboarding", "Festival Gifting"}
	occasionIDs := map[string]string{}
	for _, name := range occasions {
		var id string
		err := pool.QueryRow(ctx, `SELECT id::text FROM occasions WHERE name=$1`, name).Scan(&id)
		if err != nil {
			id, err = svc.CreateOccasion(ctx, "", "seed", Occasion{Name: name, Active: true, DefaultCampaignName: name, Greeting: "Thank you for being part of the team."})
			if err != nil {
				return err
			}
		}
		occasionIDs[name] = id
	}
	type sample struct {
		sku, name, category string
		amount              int64
		stock               bool
		variants            []VariantInput
		bundle              []string
	}
	samples := []sample{}
	names := []string{"Brass Diya Set", "Cotton Notebook", "Spice Box", "Steel Flask", "Desk Plant", "Tea Sampler", "Wool Stole", "Ceramic Mug", "Game Night", "Writing Kit", "Lantern", "Recipe Box"}
	categories := []string{"Home", "Desk", "Festive"}
	amounts := []int64{150000, 250000, 500000, 1000000}
	for i, name := range names {
		samples = append(samples, sample{
			sku: fmt.Sprintf("VY-SEED-%02d", i+1), name: name, category: categories[i%3], amount: amounts[i%4], stock: true,
			bundle: []string{name, "A note card"},
		})
	}
	samples[0].variants = []VariantInput{{Name: "Colour", Value: "Brass"}, {Name: "Colour", Value: "Copper"}}
	samples = append(samples, sample{sku: "VY-SEED-OUT", name: "Paused Hamper", category: "Festive", amount: 250000, stock: false, bundle: []string{"Paused Hamper"}})
	for _, sample := range samples {
		var exists bool
		_ = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM products WHERE sku=$1)`, sample.sku).Scan(&exists)
		if exists {
			continue
		}
		id, err := svc.CreateProduct(ctx, "", "seed", ProductInput{
			SKU: sample.sku, Name: sample.name, Description: "Fictional local sample. Not a commercial listing.",
			Category: sample.category, BandID: bandIDs[sample.amount], OccasionIDs: []string{occasionIDs["Diwali"]},
			Bundle: sample.bundle, Fulfilment: "physical", CampaignPricePaise: sample.amount,
			VendorName: "Sample Atelier", VendorSKU: "LOCAL-" + sample.sku, Variants: sample.variants,
		})
		if err != nil {
			return err
		}
		if !sample.stock {
			if err := svc.SetAvailability(ctx, "", id, "seed", false, true); err != nil {
				return err
			}
		}
	}
	pins := []Pin{{PIN: "226001", Locality: "Local fixture Hazratganj"}, {PIN: "226010", Locality: "Local fixture Gomti Nagar"}}
	for _, pin := range pins {
		var exists bool
		_ = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM service_pins WHERE pin=$1)`, pin.PIN).Scan(&exists)
		if exists {
			continue
		}
		if err := svc.AddPin(ctx, "", "seed", pin.PIN, pin.Locality); err != nil {
			return err
		}
	}
	return nil
}
