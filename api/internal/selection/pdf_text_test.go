package selection

import (
	"strings"
	"testing"
)

func TestLabelPDFTextIncludesNameAndEmptyFilter(t *testing.T) {
	raw, _, err := renderLabelPDF([]labelSheet{{
		Name: "Asha Rao", Reference: "ORD-2031-018", Campaign: "VY-18", Company: "Northwind",
	}})
	if err != nil {
		t.Fatal(err)
	}
	text := PDFPlainText(raw)
	for _, want := range []string{"Asha Rao", "ORD-2031-018", "VY-18", "Northwind"} {
		if !strings.Contains(text, want) {
			t.Fatalf("label text missing %q in %q", want, text)
		}
	}
	empty, _, err := renderLabelPDF(nil)
	if err != nil {
		t.Fatal(err)
	}
	blank := PDFPlainText(empty)
	if !strings.Contains(blank, "No orders matched these filters.") || strings.Contains(blank, "Asha Rao") {
		t.Fatalf("empty label text %q", blank)
	}
}
