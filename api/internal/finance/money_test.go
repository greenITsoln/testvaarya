package finance

import (
	"math"
	"testing"

	"varyaa/api/internal/campaign"
)

func TestGiftSubtotalsUseResolvedBudgets(t *testing.T) {
	cases := []struct {
		name    string
		amounts []int64
		want    int64
	}{
		{name: "10 x 1500", amounts: repeat(150000, 10), want: 1_500_000},
		{name: "8 x 1500 plus 2 x 2500", amounts: append(repeat(150000, 8), repeat(250000, 2)...), want: 1_700_000},
		{name: "7 x 1500 plus 3 x 2500", amounts: append(repeat(150000, 7), repeat(250000, 3)...), want: 1_800_000},
		{name: "10 x 2500", amounts: repeat(250000, 10), want: 2_500_000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rows := make([]campaign.ResolvedBudget, 0, len(tc.amounts))
			for _, amount := range tc.amounts {
				rows = append(rows, campaign.ResolvedBudget{OK: true, Band: campaign.Band{ID: "band", Amount: amount, Active: true}})
			}
			if got := campaign.SubtotalPaise(rows); got != tc.want {
				t.Fatalf("resolved subtotal %d", got)
			}
			if got, err := SumPaise(tc.amounts); err != nil || got != tc.want {
				t.Fatalf("sum %d %v", got, err)
			}
		})
	}
}

func TestIllustrativeFixtureArithmetic(t *testing.T) {
	// Fictional test policy only. These rates are not a production default.
	got, err := Calculate(Terms{GiftSubtotalPaise: 1_700_000, DeliveryPaise: 100_000, RateBps: 1800, DeliveryTaxable: true})
	if err != nil {
		t.Fatal(err)
	}
	if got.TaxablePaise != 1_800_000 || got.TaxPaise != 324_000 || got.TotalPaise != 2_124_000 {
		t.Fatalf("%#v", got)
	}
}

func TestExplicitZeroDeliveryAndMissingAreDistinct(t *testing.T) {
	got, err := Calculate(Terms{GiftSubtotalPaise: 1_500_000, DeliveryPaise: 0, RateBps: 0, DeliveryTaxable: true})
	if err != nil || got.TotalPaise != 1_500_000 || got.TaxPaise != 0 {
		t.Fatalf("%#v %v", got, err)
	}
}

func TestQuoteRejectsBadAmounts(t *testing.T) {
	if _, err := Calculate(Terms{GiftSubtotalPaise: -1, RateBps: 1800}); err != errNegative {
		t.Fatalf("negative %v", err)
	}
	if _, err := Calculate(Terms{GiftSubtotalPaise: 100, RateBps: 10001}); err != errRate {
		t.Fatalf("rate %v", err)
	}
	if _, err := SumPaise([]int64{math.MaxInt64, 1}); err != errOverflow {
		t.Fatalf("overflow %v", err)
	}
	if _, err := halfUp(math.MaxInt64, 10000); err != errOverflow {
		t.Fatalf("tax overflow %v", err)
	}
}

func TestHalfUpRounding(t *testing.T) {
	got, err := halfUp(1, 5000)
	if err != nil || got != 1 {
		t.Fatalf("half %d %v", got, err)
	}
	got, err = halfUp(1, 4999)
	if err != nil || got != 0 {
		t.Fatalf("below half %d %v", got, err)
	}
}

func repeat(amount int64, count int) []int64 {
	out := make([]int64, count)
	for i := range out {
		out[i] = amount
	}
	return out
}
