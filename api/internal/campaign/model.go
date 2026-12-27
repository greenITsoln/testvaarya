package campaign

// Campaign is the company-facing draft record.
type Campaign struct {
	ID                   string     `json:"id"`
	PublicRef            string     `json:"publicRef"`
	CompanyID            string     `json:"companyId"`
	Name                 string     `json:"name"`
	OccasionID           string     `json:"occasionId"`
	OccasionName         string     `json:"occasionName"`
	SuggestedGreeting    string     `json:"suggestedGreeting"`
	Audience             string     `json:"audience"`
	AudienceDescription  string     `json:"audienceDescription"`
	DeliveryMode         string     `json:"deliveryMode"`
	OfficeID             string     `json:"officeId,omitempty"`
	DeadlinePolicy       string     `json:"deadlinePolicy"`
	ExplicitDeadline     string     `json:"explicitDeadline,omitempty"`
	Projection           Projection `json:"projection"`
	Greeting             string     `json:"greeting"`
	LogoFileID           string     `json:"logoFileId,omitempty"`
	LogoRevision         int        `json:"logoRevision"`
	BrandingSource       string     `json:"brandingSource"`
	PlacementApproved    bool       `json:"placementApproved"`
	UnclaimedPreference  string     `json:"unclaimedPreference"`
	UnclaimedLabel       string     `json:"unclaimedLabel"`
	UnclaimedExplanation string     `json:"unclaimedExplanation"`
	CurrentStep          string     `json:"currentStep"`
	Steps                []Step     `json:"steps"`
	StepCount            int        `json:"stepCount"`
	SkipBranding         bool       `json:"skipBranding"`
	Status               string     `json:"status"`
	Version              int        `json:"version"`
	ParticipantCount     int        `json:"participantCount"`
	GiftSubtotalPaise    int64      `json:"giftSubtotalPaise"`
	CreatedAt            string     `json:"createdAt"`
	UpdatedAt            string     `json:"updatedAt"`
	SavedLabel           string     `json:"savedLabel"`
	TimeGuidance         string     `json:"timeGuidance"`
}

// Step is one visible wizard step. Billing and payment stay locked to draft review.
type Step struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Index   int    `json:"index"`
	Enabled bool   `json:"enabled"`
}

// DetailsInput is W01.
type DetailsInput struct {
	Version             int    `json:"version"`
	Name                string `json:"name"`
	OccasionID          string `json:"occasionId"`
	Audience            string `json:"audience"`
	AudienceDescription string `json:"audienceDescription"`
	DeliveryMode        string `json:"deliveryMode"`
	OfficeID            string `json:"officeId"`
	DeadlinePolicy      string `json:"deadlinePolicy"`
	ExplicitDeadline    string `json:"explicitDeadline"`
	CurrentStep         string `json:"currentStep"`
	UnclaimedPreference string `json:"unclaimedPreference"`
}

// CreateInput is the first save of a draft.
type CreateInput struct {
	DetailsInput
	IdempotencyKey string `json:"-"`
}

// BrandingInput is W02 without a new file.
type BrandingInput struct {
	Version               int    `json:"version"`
	Greeting              string `json:"greeting"`
	UseCompanyLogo        bool   `json:"useCompanyLogo"`
	SaveGreetingAsDefault bool   `json:"saveGreetingAsDefault"`
	ApprovePlacement      bool   `json:"approvePlacement"`
}

// Page is a stable campaign list page.
type Page struct {
	Items    []Campaign `json:"items"`
	Page     int        `json:"page"`
	PageSize int        `json:"pageSize"`
	Total    int        `json:"total"`
}

// ListQuery filters the company campaign dashboard.
type ListQuery struct {
	Q        string
	Status   string
	Occasion string
	Period   string
	Page     int
	PageSize int
}

// Participant is a selected recipient without a private address.
type Participant struct {
	RecipientID string `json:"recipientId"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	BudgetGroup string `json:"budgetGroup"`
	Department  string `json:"department"`
	Active      bool   `json:"active"`
	BandID      string `json:"bandId,omitempty"`
	BandLabel   string `json:"bandLabel,omitempty"`
	AmountPaise int64  `json:"amountPaise,omitempty"`
	Source      string `json:"source,omitempty"`
	Override    bool   `json:"override"`
}

// ParticipantPage keeps the full selected id set across pages.
type ParticipantPage struct {
	Items       []Participant `json:"items"`
	SelectedIDs []string      `json:"selectedIds"`
	Page        int           `json:"page"`
	PageSize    int           `json:"pageSize"`
	Total       int           `json:"total"`
}

// ParticipantInput replaces the selected set and can union a filtered match.
type ParticipantInput struct {
	Version      int      `json:"version"`
	RecipientIDs []string `json:"recipientIds"`
	RemoveIDs    []string `json:"removeIds"`
	SelectAll    bool     `json:"selectAllMatching"`
	Q            string   `json:"q"`
	BudgetGroup  string   `json:"budgetGroup"`
	Department   string   `json:"department"`
}

// GroupBudget assigns one band to a recipient budget group.
type GroupBudget struct {
	BudgetGroup string `json:"budgetGroup"`
	BandID      string `json:"bandId"`
}

// OverrideBudget is an explicit campaign-only band for one recipient.
type OverrideBudget struct {
	RecipientID string `json:"recipientId"`
	BandID      string `json:"bandId"`
}

// BudgetInput is the campaign allocation. Amounts are never accepted from the client.
type BudgetInput struct {
	Version         int              `json:"version"`
	Mode            string           `json:"mode"`
	DefaultBandID   string           `json:"defaultBandId"`
	ExcludeImported bool             `json:"excludeImportedDefaults"`
	Groups          []GroupBudget    `json:"groups"`
	Overrides       []OverrideBudget `json:"overrides"`
	ClearOverrides  []string         `json:"clearOverrides"`
}

// BudgetSummary is the authoritative draft gift subtotal.
type BudgetSummary struct {
	RecipientCount    int          `json:"recipientCount"`
	AssignedCount     int          `json:"assignedCount"`
	MissingCount      int          `json:"missingCount"`
	Groups            []GroupTotal `json:"groups"`
	Bands             []BandTotal  `json:"bands"`
	OverrideCount     int          `json:"overrideCount"`
	GiftSubtotalPaise int64        `json:"giftSubtotalPaise"`
	Authoritative     bool         `json:"authoritative"`
	Label             string       `json:"label"`
}

// GroupTotal is the resolved sum for one budget group.
type GroupTotal struct {
	BudgetGroup    string `json:"budgetGroup"`
	RecipientCount int    `json:"recipientCount"`
	BandLabel      string `json:"bandLabel,omitempty"`
	TotalPaise     int64  `json:"totalPaise"`
}

// BandTotal is the resolved sum for one budget band.
type BandTotal struct {
	BandID         string `json:"bandId"`
	Label          string `json:"label"`
	RecipientCount int    `json:"recipientCount"`
	TotalPaise     int64  `json:"totalPaise"`
}

// GiftView is an HR product card. Vendor cost is not included.
type GiftView struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Description        string   `json:"description"`
	BandID             string   `json:"bandId"`
	BandLabel          string   `json:"bandLabel"`
	Contents           []string `json:"contents"`
	Variants           []string `json:"variants"`
	ImageIDs           []string `json:"imageIds"`
	CampaignPricePaise int64    `json:"campaignPricePaise"`
	InStock            bool     `json:"inStock"`
	Active             bool     `json:"active"`
	Excluded           bool     `json:"excluded"`
	Eligible           bool     `json:"eligible"`
}

// GiftBand groups the pool for one assigned band.
type GiftBand struct {
	BandID        string     `json:"bandId"`
	Label         string     `json:"label"`
	EligibleCount int        `json:"eligibleCount"`
	MeetsMinimum  bool       `json:"meetsMinimum"`
	Products      []GiftView `json:"products"`
}

// GiftPool is the W04 catalogue view.
type GiftPool struct {
	Bands   []GiftBand `json:"bands"`
	Message string     `json:"message,omitempty"`
}

// PoolInput replaces exclusions. Omitted products are restored.
type PoolInput struct {
	Version             int      `json:"version"`
	ExcludedProductIDs  []string `json:"excludedProductIds"`
	UnclaimedPreference string   `json:"unclaimedPreference"`
}

// Issue points a failed readiness check at a wizard step.
type Issue struct {
	Step    string `json:"step"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Readiness is the Phase 11 handoff. It does not create a quotation.
type Readiness struct {
	Ready   bool    `json:"ready"`
	Status  string  `json:"status"`
	Message string  `json:"message"`
	Issues  []Issue `json:"issues"`
	Version int     `json:"version"`
}

// DuplicateInput copies a draft. Recipient copy is off unless requested.
type DuplicateInput struct {
	Version        int    `json:"version"`
	CopyRecipients bool   `json:"copyRecipients"`
	IdempotencyKey string `json:"-"`
}

// DuplicateResult is the new draft plus revalidation notes.
type DuplicateResult struct {
	Campaign Campaign `json:"campaign"`
	Warnings []string `json:"warnings"`
}

// Options are the authenticated form lists for W01–W04.
type Options struct {
	Occasions    []OccasionOption `json:"occasions"`
	Bands        []BandOption     `json:"bands"`
	Offices      []OfficeOption   `json:"offices"`
	SkipBranding bool             `json:"skipBranding"`
}

type OccasionOption struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	DefaultCampaignName string `json:"defaultCampaignName"`
	Greeting            string `json:"greeting"`
	CutoffOn            string `json:"cutoffOn,omitempty"`
}

type BandOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	AmountPaise int64  `json:"amountPaise"`
}

type OfficeOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	PIN   string `json:"pin"`
}
