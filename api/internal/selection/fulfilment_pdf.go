package selection

import (
	"bytes"

	"github.com/go-pdf/fpdf"
	"varyaa/api/internal/finance"
)

type labelSheet struct {
	Name, Reference, Campaign, Company string
}

type packingLine struct {
	Reference, Name, Gift, Delivery, Status, Address string
}

func renderLabelPDF(labels []labelSheet) ([]byte, int, error) {
	path, err := finance.PDFFontPath()
	if err != nil {
		return nil, 0, err
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetMargins(12, 12, 12)
	pdf.SetAutoPageBreak(true, 12)
	pdf.AddUTF8Font("deja", "", path)
	if len(labels) == 0 {
		pdf.AddPage()
		pdf.SetFont("deja", "", 12)
		pdf.CellFormat(0, 8, "No orders matched these filters.", "", 1, "L", false, 0, "")
	}
	colWidth := 92.0
	rowHeight := 40.0
	x0, y0 := 12.0, 12.0
	for i, label := range labels {
		if i%6 == 0 {
			pdf.AddPage()
		}
		slot := i % 6
		col := slot % 2
		row := slot / 2
		x := x0 + float64(col)*colWidth
		y := y0 + float64(row)*rowHeight
		pdf.Rect(x, y, colWidth-4, rowHeight-4, "D")
		pdf.SetXY(x+2, y+3)
		pdf.SetFont("deja", "", 14)
		pdf.MultiCell(colWidth-8, 6, label.Name, "", "C", false)
		pdf.SetFont("deja", "", 9)
		pdf.SetX(x + 2)
		pdf.MultiCell(colWidth-8, 4, label.Company+"\n"+label.Campaign+"\n"+label.Reference, "", "C", false)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), pdf.PageCount(), nil
}

func renderPackingPDF(title string, lines []packingLine) ([]byte, int, error) {
	path, err := finance.PDFFontPath()
	if err != nil {
		return nil, 0, err
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetMargins(12, 14, 12)
	pdf.SetAutoPageBreak(true, 16)
	pdf.AddUTF8Font("deja", "", path)
	writePackingHeader := func() {
		pdf.SetFont("deja", "", 14)
		pdf.CellFormat(0, 8, title, "", 1, "L", false, 0, "")
		pdf.SetFont("deja", "", 9)
		pdf.CellFormat(26, 7, "Reference", "B", 0, "L", false, 0, "")
		pdf.CellFormat(36, 7, "Employee", "B", 0, "L", false, 0, "")
		pdf.CellFormat(48, 7, "Gift", "B", 0, "L", false, 0, "")
		pdf.CellFormat(18, 7, "Mode", "B", 0, "L", false, 0, "")
		pdf.CellFormat(22, 7, "Status", "B", 0, "L", false, 0, "")
		pdf.CellFormat(38, 7, "Address / PIN", "B", 1, "L", false, 0, "")
	}
	pdf.AddPage()
	writePackingHeader()
	if len(lines) == 0 {
		pdf.CellFormat(0, 7, "No packed orders matched these filters.", "", 1, "L", false, 0, "")
	}
	for _, line := range lines {
		if pdf.GetY() > 250 {
			pdf.AddPage()
			writePackingHeader()
		}
		pdf.CellFormat(26, 6, line.Reference, "", 0, "L", false, 0, "")
		pdf.CellFormat(36, 6, line.Name, "", 0, "L", false, 0, "")
		pdf.CellFormat(48, 6, truncate(line.Gift, 42), "", 0, "L", false, 0, "")
		pdf.CellFormat(18, 6, line.Delivery, "", 0, "L", false, 0, "")
		pdf.CellFormat(22, 6, line.Status, "", 0, "L", false, 0, "")
		pdf.CellFormat(38, 6, truncate(line.Address, 34), "", 1, "L", false, 0, "")
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), pdf.PageCount(), nil
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max-1] + "…"
}
