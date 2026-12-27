package finance

// TaxInvoice is one uploaded external tax invoice PDF.
type TaxInvoice struct {
	ID            string `json:"id"`
	InvoiceNumber string `json:"invoiceNumber"`
	InvoiceDate   string `json:"invoiceDate"`
	CompanyID     string `json:"companyId"`
	CampaignID    string `json:"campaignId"`
	CampaignRef   string `json:"campaignRef"`
	CampaignName  string `json:"campaignName"`
	FileID        string `json:"fileId"`
	UploadedAt    string `json:"uploadedAt"`
	Notes         string `json:"notes,omitempty"`
}

// PaymentHistoryEntry is one captured ledger credit tied to a quotation reference.
type PaymentHistoryEntry struct {
	CapturedAt      string `json:"capturedAt"`
	Purpose         string `json:"purpose"`
	QuotationID     string `json:"quotationId"`
	QuotationRef    string `json:"quotationReference"`
	QuotationVer    int    `json:"quotationVersion"`
	AmountPaise     int64  `json:"amountPaise"`
	PaymentStatus   string `json:"paymentStatus"`
}

// QuotationFinanceRow is a quotation line on finance dashboards (not a tax invoice).
type QuotationFinanceRow struct {
	ID              string `json:"id"`
	Reference       string `json:"reference"`
	Version         int    `json:"version"`
	TotalPaise      int64  `json:"totalPaise"`
	EffectiveStatus string `json:"effectiveStatus"`
	PaymentStatus   string `json:"paymentStatus"`
	Purpose         string `json:"purpose"`
	IssuedAt        string `json:"issuedAt,omitempty"`
}

// CampaignFinanceSummary is one campaign on a finance dashboard.
type CampaignFinanceSummary struct {
	CompanyID          string                `json:"companyId"`
	CompanyName        string                `json:"companyName"`
	CampaignID         string                `json:"campaignId"`
	CampaignRef        string                `json:"campaignRef"`
	CampaignName       string                `json:"campaignName"`
	CampaignStatus     string                `json:"campaignStatus"`
	PaymentStatus      string                `json:"paymentStatus"`
	InvoiceStatus      string                `json:"invoiceStatus"`
	PaidPaise          int64                 `json:"paidPaise"`
	OutstandingPaise   int64                 `json:"outstandingPaise"`
	HasPaidCapture     bool                  `json:"hasPaidCapture"`
	InvoiceCount       int                   `json:"invoiceCount"`
	SelectionDeadline  string                `json:"selectionDeadline,omitempty"`
	Quotations         []QuotationFinanceRow `json:"quotations"`
	Payments           []PaymentHistoryEntry `json:"payments"`
	Invoices           []TaxInvoice          `json:"invoices"`
	InvoiceReady       bool                  `json:"invoiceReady"`
	InvoiceReadyNotice string                `json:"invoiceReadyNotice,omitempty"`
	Unused             *CampaignUnused       `json:"unused,omitempty"`
}

// CampaignUnused mirrors participation unused settlement fields without importing participation.
type CampaignUnused struct {
	HistoricalPrincipalPaise  *int64 `json:"historicalPrincipalPaise,omitempty"`
	OutstandingPrincipalPaise int64  `json:"outstandingPrincipalPaise"`
	Preference                string `json:"preference"`
	SettlementType            string `json:"settlementType,omitempty"`
	SettlementStatus          string `json:"settlementStatus,omitempty"`
	SettlementAmountPaise     int64  `json:"settlementAmountPaise,omitempty"`
}

// AdminFinanceQuery filters the admin finance dashboard.
type AdminFinanceQuery struct {
	CompanyID      string
	CampaignID     string
	PaymentStatus  string
	InvoiceStatus  string
	PaidNoInvoice  bool
	Page           int
	PageSize       int
}

// AdminFinancePage is a paginated admin finance list.
type AdminFinancePage struct {
	Items     []CampaignFinanceSummary `json:"items"`
	Page      int                      `json:"page"`
	PageSize  int                      `json:"pageSize"`
	Total     int                      `json:"total"`
	Companies []AdminFinanceFilter     `json:"companies"`
	Campaigns []AdminFinanceFilter     `json:"campaigns"`
}

// AdminFinanceFilter is a select option.
type AdminFinanceFilter struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// CompanyFinanceReport is the company Finance & Reports view.
type CompanyFinanceReport struct {
	CompanyID string                   `json:"companyId"`
	Campaigns []CampaignFinanceSummary `json:"campaigns"`
	Copy      string                   `json:"copy"`
}

// UploadInvoiceInput is the metadata for an external invoice upload.
type UploadInvoiceInput struct {
	InvoiceNumber string
	InvoiceDate   string
	Notes         string
}