package finance

import "varyaa/api/internal/campaign"

// Billing is campaign-specific billing. Saving it does not change company defaults
// unless SaveAsDefault is set.
type Billing struct {
	LegalName     string `json:"legalName"`
	Line1         string `json:"line1"`
	City          string `json:"city"`
	State         string `json:"state"`
	PIN           string `json:"pin"`
	GSTIN         string `json:"gstin,omitempty"`
	PONumber      string `json:"poNumber,omitempty"`
	Phone         string `json:"phone,omitempty"`
	Email         string `json:"email,omitempty"`
	SaveAsDefault bool   `json:"saveAsDefault,omitempty"`
	Version       int    `json:"version,omitempty"`
}

// Breakdown is the server calculation shown before and after submission.
type Breakdown struct {
	Currency             string               `json:"currency"`
	GiftSubtotalPaise    int64                `json:"giftSubtotalPaise"`
	DeliveryPaise        *int64               `json:"deliveryPaise"`
	TaxablePaise         *int64               `json:"taxablePaise"`
	RateBps              *int                 `json:"rateBps"`
	TaxPaise             *int64               `json:"taxPaise"`
	TotalPaise           *int64               `json:"totalPaise"`
	TaxLabel             string               `json:"taxLabel,omitempty"`
	Bands                []campaign.BandTotal `json:"bands"`
	Revision             string               `json:"revision"`
	CommercialReady      bool                 `json:"commercialReady"`
	Profile              string               `json:"profile"`
	Disclosure           string               `json:"disclosure,omitempty"`
	ConfigurationCode    string               `json:"configurationCode,omitempty"`
	ConfigurationMessage string               `json:"configurationMessage,omitempty"`
	Rounding             string               `json:"rounding"`
}

// Preview is the W05 review payload. Amounts are server-owned.
type Preview struct {
	Campaign       campaign.Campaign  `json:"campaign"`
	CompanyName    string             `json:"companyName"`
	OfficeLabel    string             `json:"officeLabel,omitempty"`
	OfficeCity     string             `json:"officeCity,omitempty"`
	OfficePIN      string             `json:"officePIN,omitempty"`
	DeadlineLabel  string             `json:"deadlineLabel"`
	ArrivalLabel   string             `json:"arrivalLabel"`
	Unclaimed      string             `json:"unclaimedPreference"`
	UnclaimedLabel string             `json:"unclaimedLabel"`
	Billing        Billing            `json:"billing"`
	Breakdown      Breakdown          `json:"breakdown"`
	Readiness      campaign.Readiness `json:"readiness"`
	Copy           string             `json:"copy"`
	Products       []QuoteProduct     `json:"products"`
}

// QuoteProduct is a gift in the submitted or preview pool.
type QuoteProduct struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	BandLabel   string `json:"bandLabel"`
	PricePaise  int64  `json:"pricePaise"`
	InStock     bool   `json:"inStock"`
	LiveInStock *bool  `json:"liveInStock,omitempty"`
}

// SubmitInput confirms the reviewed calculation. Client totals are ignored.
type SubmitInput struct {
	Version             int    `json:"version"`
	CalculationRevision string `json:"calculationRevision"`
	Confirm             bool   `json:"confirm"`
	TotalPaise          int64  `json:"totalPaise,omitempty"`
}

// Quote is one immutable quotation version.
type Quote struct {
	ID                string               `json:"id"`
	CampaignID        string               `json:"campaignId"`
	Reference         string               `json:"reference"`
	Version           int                  `json:"version"`
	Lifecycle         string               `json:"lifecycle"`
	EffectiveStatus   string               `json:"effectiveStatus"`
	Currency          string               `json:"currency"`
	GiftSubtotalPaise int64                `json:"giftSubtotalPaise"`
	DeliveryPaise     int64                `json:"deliveryPaise"`
	TaxablePaise      int64                `json:"taxablePaise"`
	RateBps           int                  `json:"rateBps"`
	TaxPaise          int64                `json:"taxPaise"`
	TotalPaise        int64                `json:"totalPaise"`
	TaxLabel          string               `json:"taxLabel"`
	Profile           string               `json:"profile"`
	Disclosure        string               `json:"disclosure,omitempty"`
	Billing           Billing              `json:"billing"`
	CompanyName       string               `json:"companyName"`
	CampaignRef       string               `json:"campaignRef"`
	CampaignName      string               `json:"campaignName"`
	RecipientCount    int                  `json:"recipientCount"`
	DeliveryMode      string               `json:"deliveryMode"`
	Bands             []campaign.BandTotal `json:"bands"`
	Products          []QuoteProduct       `json:"products,omitempty"`
	IssuedAt          string               `json:"issuedAt"`
	ExpiresAt         string               `json:"expiresAt"`
	IssuedLabel       string               `json:"issuedLabel"`
	ExpiresLabel      string               `json:"expiresLabel"`
	FinancePath       string               `json:"financePath,omitempty"`
	PaymentStatus     string               `json:"paymentStatus"`
	Payable           bool                 `json:"payable"`
	Copy              string               `json:"copy"`
}

// FinanceView is the payment-only page. It has no employee or vendor fields.
type FinanceView struct {
	CompanyName       string `json:"companyName"`
	BillingName       string `json:"billingName"`
	CampaignRef       string `json:"campaignRef"`
	Reference         string `json:"reference"`
	Version           int    `json:"version"`
	RecipientCount    int    `json:"recipientCount"`
	GiftSubtotalPaise int64  `json:"giftSubtotalPaise"`
	DeliveryPaise     int64  `json:"deliveryPaise"`
	TaxLabel          string `json:"taxLabel"`
	TaxPaise          int64  `json:"taxPaise"`
	TotalPaise        int64  `json:"totalPaise"`
	Currency          string `json:"currency"`
	EffectiveStatus   string `json:"effectiveStatus"`
	PaymentStatus     string `json:"paymentStatus"`
	Payable           bool   `json:"payable"`
	ExpiresLabel      string `json:"expiresLabel"`
	Disclosure        string `json:"disclosure,omitempty"`
	Copy              string `json:"copy"`
	Message           string `json:"message"`
}

// AdminQuote is the short admin list row.
type AdminQuote struct {
	ID              string `json:"id"`
	Reference       string `json:"reference"`
	Version         int    `json:"version"`
	CompanyName     string `json:"companyName"`
	CampaignRef     string `json:"campaignRef"`
	TotalPaise      int64  `json:"totalPaise"`
	EffectiveStatus string `json:"effectiveStatus"`
	PaymentStatus   string `json:"paymentStatus"`
	ExpiresLabel    string `json:"expiresLabel"`
}
