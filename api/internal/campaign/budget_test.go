package campaign

import "testing"

func TestBudgetPrecedenceAndFixtureSubtotals(t *testing.T) {
	low := Band{ID: "low", Label: "INR 1500", Amount: 150000, Active: true}
	high := Band{ID: "high", Label: "INR 2500", Amount: 250000, Active: true}
	rows := make([]ResolvedBudget, 0, 10)
	for i := 0; i < 8; i++ {
		rows = append(rows, Resolve(Sources{Imported: &low, Campaign: &high}))
	}
	for i := 0; i < 2; i++ {
		rows = append(rows, Resolve(Sources{Imported: &high, Campaign: &low}))
	}
	if SubtotalPaise(rows) != 1_700_000 {
		t.Fatalf("fixture subtotal %d", SubtotalPaise(rows))
	}
	rows[0] = Resolve(Sources{Override: &high, Imported: &low, Campaign: &low})
	if rows[0].Source != "override" || SubtotalPaise(rows) != 1_800_000 {
		t.Fatalf("override subtotal %d %#v", SubtotalPaise(rows), rows[0])
	}
	cleared := Resolve(Sources{Imported: &low, Campaign: &high})
	if cleared.Source != "imported" || cleared.Band.Amount != 150000 {
		t.Fatalf("restored %#v", cleared)
	}
	uniform := Resolve(Sources{Imported: &low, Group: &high, Campaign: &low, ExcludeImported: true})
	if uniform.Source != "group" {
		t.Fatalf("group before campaign %#v", uniform)
	}
	everyone := Resolve(Sources{Imported: &low, Campaign: &high, ExcludeImported: true})
	if everyone.Source != "campaign" || everyone.Band.Amount != 250000 {
		t.Fatalf("uniform %#v", everyone)
	}
	disabled := low
	disabled.Active = false
	missing := Resolve(Sources{Imported: &disabled, Campaign: &high})
	if missing.OK || missing.Source != "imported" {
		t.Fatalf("disabled band must not fall through %#v", missing)
	}
	if SubtotalPaise([]ResolvedBudget{missing, everyone}) != 250000 {
		t.Fatal("missing budget excluded from subtotal")
	}
}
