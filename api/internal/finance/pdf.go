package finance

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
)

//go:embed fonts/DejaVuSans.ttf
var dejaVu []byte

// Document is the quotation or order summary rendered to PDF.
type Document struct {
	Draft          bool
	Supplier       Supplier
	Billing        Billing
	CompanyName    string
	CampaignRef    string
	CampaignName   string
	Reference      string
	Version        int
	IssuedLabel    string
	ExpiresLabel   string
	PONumber       string
	RecipientCount int
	Bands          []BandLine
	GiftSubtotal   int64
	Delivery       int64
	TaxLabel       string
	Tax            int64
	Total          int64
	DeliveryMode   string
	PaymentURL     string
	Notes          []string
}

// BandLine is one budget-band row.
type BandLine struct {
	Label  string
	Count  int
	Amount int64
}

// Render writes a quotation PDF. Issued amounts must already come from a snapshot.
func Render(doc Document) ([]byte, int, error) {
	path, err := fontFile()
	if err != nil {
		return nil, 0, err
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetMargins(16, 16, 16)
	pdf.SetAutoPageBreak(true, 18)
	pdf.AddUTF8Font("deja", "", path)
	pdf.AddPage()
	pdf.SetFont("deja", "", 18)
	title := "Quotation / Order Summary"
	if doc.Draft {
		title = "DRAFT — " + title
	}
	pdf.CellFormat(0, 10, title, "", 1, "L", false, 0, "")
	pdf.SetFont("deja", "", 10)
	pdf.MultiCell(0, 5, "This document is not a tax invoice.", "", "L", false)
	pdf.Ln(2)
	writePair(pdf, "From", supplierBlock(doc.Supplier))
	writePair(pdf, "To", customerBlock(doc))
	pdf.Ln(2)
	writePair(pdf, "Campaign", doc.CampaignRef+" · "+doc.CampaignName)
	if doc.Reference != "" {
		writePair(pdf, "Quotation", fmt.Sprintf("%s · version %d", doc.Reference, doc.Version))
	}
	writePair(pdf, "Issued", doc.IssuedLabel)
	writePair(pdf, "Valid until", doc.ExpiresLabel)
	if strings.TrimSpace(doc.PONumber) != "" {
		writePair(pdf, "Purchase order", doc.PONumber)
	}
	writePair(pdf, "Recipients", strconv.Itoa(doc.RecipientCount))
	writePair(pdf, "Delivery", deliveryLabel(doc.DeliveryMode))
	pdf.Ln(3)
	pdf.SetFont("deja", "", 11)
	pdf.CellFormat(110, 8, "Description", "B", 0, "L", false, 0, "")
	pdf.CellFormat(30, 8, "Count", "B", 0, "R", false, 0, "")
	pdf.CellFormat(34, 8, "Amount", "B", 1, "R", false, 0, "")
	pdf.SetFont("deja", "", 10)
	for _, band := range doc.Bands {
		pdf.CellFormat(110, 7, band.Label, "", 0, "L", false, 0, "")
		pdf.CellFormat(30, 7, strconv.Itoa(band.Count), "", 0, "R", false, 0, "")
		pdf.CellFormat(34, 7, FormatINR(band.Amount), "", 1, "R", false, 0, "")
	}
	pdf.CellFormat(140, 7, "Gift subtotal", "", 0, "L", false, 0, "")
	pdf.CellFormat(34, 7, FormatINR(doc.GiftSubtotal), "", 1, "R", false, 0, "")
	pdf.CellFormat(140, 7, "Delivery", "", 0, "L", false, 0, "")
	pdf.CellFormat(34, 7, FormatINR(doc.Delivery), "", 1, "R", false, 0, "")
	label := doc.TaxLabel
	if label == "" {
		label = "GST"
	}
	pdf.CellFormat(140, 7, label, "", 0, "L", false, 0, "")
	pdf.CellFormat(34, 7, FormatINR(doc.Tax), "", 1, "R", false, 0, "")
	pdf.SetFont("deja", "", 12)
	pdf.CellFormat(140, 8, "Total payable", "T", 0, "L", false, 0, "")
	pdf.CellFormat(34, 8, FormatINR(doc.Total), "T", 1, "R", false, 0, "")
	pdf.SetFont("deja", "", 10)
	pdf.Ln(4)
	pdf.MultiCell(0, 5, NoPlatformFee, "", "L", false)
	if doc.PaymentURL != "" && !doc.Draft {
		pdf.Ln(2)
		pdf.MultiCell(0, 5, "Secure payment-only link: "+doc.PaymentURL, "", "L", false)
	}
	for _, note := range doc.Notes {
		pdf.Ln(1)
		pdf.MultiCell(0, 5, note, "", "L", false)
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), pdf.PageCount(), nil
}

func writePair(pdf *fpdf.Fpdf, label, value string) {
	pdf.SetFont("deja", "", 10)
	pdf.CellFormat(32, 5, label, "", 0, "L", false, 0, "")
	pdf.MultiCell(0, 5, value, "", "L", false)
}

func supplierBlock(s Supplier) string {
	parts := []string{s.LegalName, s.Address}
	if s.GSTIN != "" {
		parts = append(parts, "GSTIN "+s.GSTIN)
	}
	if s.PAN != "" {
		parts = append(parts, "PAN "+s.PAN)
	}
	return strings.Join(nonEmpty(parts), "\n")
}

func customerBlock(doc Document) string {
	bill := doc.Billing
	name := bill.LegalName
	if name == "" {
		name = doc.CompanyName
	}
	parts := []string{name, bill.Line1, strings.TrimSpace(bill.City + " " + bill.State + " " + bill.PIN)}
	if bill.GSTIN != "" {
		parts = append(parts, "GSTIN "+bill.GSTIN)
	}
	return strings.Join(nonEmpty(parts), "\n")
}

func nonEmpty(parts []string) []string {
	out := []string{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func deliveryLabel(mode string) string {
	if mode == "office" {
		return "Deliver to our office"
	}
	return "Deliver to each person"
}

// FormatINR prints an integer paise amount with the rupee sign and two decimals.
func FormatINR(paise int64) string {
	sign := ""
	if paise < 0 {
		sign = "-"
		paise = -paise
	}
	rupees := paise / 100
	rem := paise % 100
	return sign + "₹" + groupINR(rupees) + "." + fmt.Sprintf("%02d", rem)
}

func groupINR(n int64) string {
	raw := strconv.FormatInt(n, 10)
	if len(raw) <= 3 {
		return raw
	}
	head := raw[:len(raw)-3]
	tail := raw[len(raw)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	if head != "" {
		parts = append([]string{head}, parts...)
	}
	return strings.Join(parts, ",") + "," + tail
}

// PDFFontPath returns the bundled UTF-8 font used for operational PDFs.
func PDFFontPath() (string, error) {
	return fontFile()
}

func fontFile() (string, error) {
	dir := filepath.Join(os.TempDir(), "varyaa-finance-fonts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "DejaVuSans.ttf")
	if _, err := os.Stat(path); err != nil {
		if err := os.WriteFile(path, dejaVu, 0o600); err != nil {
			return "", err
		}
	}
	return path, nil
}
