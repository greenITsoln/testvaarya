package campaign

import "testing"

func TestTwoDistinctGiftsPerBand(t *testing.T) {
	one := []Gift{{ID: "a", BandID: "b", Active: true, InStock: true, VariantN: 2}}
	if EligibleCount(one, "b") != 1 || BandMeetsMinimum(one, "b") {
		t.Fatal("variants of one product are one gift")
	}
	two := append(one, Gift{ID: "c", BandID: "b", Active: true, InStock: true})
	if !BandMeetsMinimum(two, "b") {
		t.Fatal("two products")
	}
	excluded := []Gift{
		{ID: "a", BandID: "b", Active: true, InStock: true},
		{ID: "c", BandID: "b", Active: true, InStock: true},
		{ID: "d", BandID: "b", Active: true, InStock: true, Excluded: true},
	}
	if EligibleCount(excluded, "b") != 2 {
		t.Fatal("one exclusion still leaves two")
	}
	excluded[1].Excluded = true
	if BandMeetsMinimum(excluded, "b") {
		t.Fatal("two exclusions fail")
	}
	mixed := []Gift{
		{ID: "a", BandID: "b", Active: true, InStock: false},
		{ID: "c", BandID: "b", Active: false, InStock: true},
		{ID: "d", BandID: "other", Active: true, InStock: true},
		{ID: "e", BandID: "b", Active: true, InStock: true},
	}
	if EligibleCount(mixed, "b") != 1 {
		t.Fatalf("stock, active and band filters %d", EligibleCount(mixed, "b"))
	}
	other := []Gift{
		{ID: "x", BandID: "high", Active: true, InStock: true},
		{ID: "y", BandID: "high", Active: true, InStock: true},
	}
	if BandMeetsMinimum(append(mixed, other...), "b") || !BandMeetsMinimum(append(mixed, other...), "high") {
		t.Fatal("bands are independent")
	}
}
