package participation

import "testing"

func TestCoverUnusedBoundary(t *testing.T) {
	rows := []entitlement{{ID: "a", Amount: 150_000}, {ID: "b", Amount: 250_000}}
	got, ok := cover(rows, 400_000)
	if !ok || len(got) != 2 {
		t.Fatalf("full cover %#v %v", got, ok)
	}
	if sum := rows[0].Amount + rows[1].Amount; sum != 400_000 {
		t.Fatal(sum)
	}
	if _, ok = cover(rows, 100_000); ok {
		t.Fatal("split entitlement was accepted")
	}
	got, ok = cover(rows, 150_000)
	if !ok || len(got) != 1 || got[0] != "a" {
		t.Fatalf("prefix %#v %v", got, ok)
	}
	if _, ok = cover(rows, 500_000); ok {
		t.Fatal("amount above the balance was accepted")
	}
}
