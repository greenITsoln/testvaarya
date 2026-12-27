package platform

import "testing"

func TestSafeCSVCell(t *testing.T) {
	if SafeCSVCell("=SUM(1,1)") == "=SUM(1,1)" {
		t.Fatal("formula not neutralised")
	}
	if SafeCSVCell("normal") != "normal" {
		t.Fatal("plain value changed")
	}
}