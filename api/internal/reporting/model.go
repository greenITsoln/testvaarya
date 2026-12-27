package reporting

// ListQuery filters company dashboard, reports and exports.
type ListQuery struct {
	Q        string
	Status   string
	Occasion string
	Period   string
	Page     int
	PageSize int
}

// PendingAction is one HR or Admin item that needs attention.
type PendingAction struct {
	Label      string `json:"label"`
	Href       string `json:"href"`
	CampaignID string `json:"campaignId,omitempty"`
	Kind       string `json:"kind"`
}

// UpcomingOccasion is a catalogue occasion HR can plan against.
type UpcomingOccasion struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	CutoffOn string `json:"cutoffOn,omitempty"`
}

// ParticipationMetrics counts funded and selected recipients without superseded rows.
type ParticipationMetrics struct {
	FundedCount             int `json:"fundedCount"`
	SelectedCount           int `json:"selectedCount"`
	PendingSelectionCount   int `json:"pendingSelectionCount"`
	PendingFundingCount     int `json:"pendingFundingCount"`
	ReselectionRequiredCount int `json:"reselectionRequiredCount"`
}

// DeliveryMetrics summarises fulfilment progress.
type DeliveryMetrics struct {
	OrderCount     int `json:"orderCount"`
	DeliveredCount int `json:"deliveredCount"`
	InProgressCount int `json:"inProgressCount"`
}

// DashboardTotals aggregates the filtered campaign set.
type DashboardTotals struct {
	CampaignCount          int   `json:"campaignCount"`
	FundedParticipants     int   `json:"fundedParticipants"`
	SelectedRecipients     int   `json:"selectedRecipients"`
	PendingRecipients      int   `json:"pendingRecipients"`
	ReselectionRequired    int   `json:"reselectionRequired"`
	PaidPaise              int64 `json:"paidPaise"`
	OutstandingPaise       int64 `json:"outstandingPaise"`
	UnusedPrincipalPaise   int64 `json:"unusedPrincipalPaise"`
	OpenIssueCount         int   `json:"openIssueCount"`
	InvoiceReadyCount      int   `json:"invoiceReadyCount"`
	DeliveredCount         int   `json:"deliveredCount"`
	OrderCount             int   `json:"orderCount"`
}

// CampaignDashboardRow is one campaign on the HR dashboard.
type CampaignDashboardRow struct {
	CampaignID           string               `json:"campaignId"`
	PublicRef            string               `json:"publicRef"`
	Name                 string               `json:"name"`
	Status               string               `json:"status"`
	OccasionName         string               `json:"occasionName"`
	UpdatedAt            string               `json:"updatedAt"`
	PaymentStatus        string               `json:"paymentStatus"`
	InvoiceStatus        string               `json:"invoiceStatus"`
	PaidPaise            int64                `json:"paidPaise"`
	OutstandingPaise     int64                `json:"outstandingPaise"`
	InvoiceCount         int                  `json:"invoiceCount"`
	InvoiceReady         bool                 `json:"invoiceReady"`
	SelectionDeadline    string               `json:"selectionDeadline,omitempty"`
	UnclaimedPreference  string               `json:"unclaimedPreference"`
	Participation        ParticipationMetrics `json:"participation"`
	Delivery             DeliveryMetrics      `json:"delivery"`
	OpenIssueCount       int                  `json:"openIssueCount"`
	UnusedPrincipalPaise int64                `json:"unusedPrincipalPaise"`
}

// CompanyDashboard is the database-backed HR dashboard payload.
type CompanyDashboard struct {
	CompanyID           string                 `json:"companyId"`
	Totals              DashboardTotals        `json:"totals"`
	StatusLine          string                 `json:"statusLine"`
	NeedsAttention      bool                   `json:"needsAttention"`
	PendingActions      []PendingAction        `json:"pendingActions"`
	UpcomingOccasions   []UpcomingOccasion     `json:"upcomingOccasions"`
	Campaigns           []CampaignDashboardRow `json:"campaigns"`
	Page                int                    `json:"page"`
	PageSize            int                    `json:"pageSize"`
	Total               int                    `json:"total"`
	OccasionOptions     []FilterOption         `json:"occasionOptions"`
}

// FilterOption is a select option for dashboard filters.
type FilterOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// AdminOverviewQuery filters the admin operational overview.
type AdminOverviewQuery struct {
	CompanyID     string
	PaidNoInvoice bool
	PaymentStatus string
	Search        string
	Page          int
	PageSize      int
}

// AdminSummary counts platform-wide operational items.
type AdminSummary struct {
	CompanyCount           int `json:"companyCount"`
	SubmittedCampaignCount int `json:"submittedCampaignCount"`
	PaidCampaignCount      int `json:"paidCampaignCount"`
	OpenEnquiryCount       int `json:"openEnquiryCount"`
	OpenExceptionCount     int `json:"openExceptionCount"`
	PendingSelectionCount  int `json:"pendingSelectionCount"`
	PaidNoInvoiceCount     int `json:"paidNoInvoiceCount"`
	OpenIssueCount         int `json:"openIssueCount"`
}

// AdminCompanyRow is one company on the admin overview.
type AdminCompanyRow struct {
	CompanyID     string `json:"companyId"`
	CompanyName   string `json:"companyName"`
	HRName        string `json:"hrName"`
	HRContact     string `json:"hrContact"`
	GSTIN         string `json:"gstin"`
	CampaignCount int    `json:"campaignCount"`
	TotalPaidPaise int64 `json:"totalPaidPaise"`
	LastActivity  string `json:"lastActivity,omitempty"`
	AdminNotes    string `json:"adminNotes,omitempty"`
}

// AdminCampaignRow is one campaign row on the admin overview.
type AdminCampaignRow struct {
	CompanyID          string `json:"companyId"`
	CompanyName        string `json:"companyName"`
	CampaignID         string `json:"campaignId"`
	CampaignRef        string `json:"campaignRef"`
	CampaignName       string `json:"campaignName"`
	CampaignStatus     string `json:"campaignStatus"`
	PaymentStatus      string `json:"paymentStatus"`
	PaidPaise          int64  `json:"paidPaise"`
	InvoiceStatus      string `json:"invoiceStatus"`
	InvoiceCount       int    `json:"invoiceCount"`
	SelectionDeadline  string `json:"selectionDeadline,omitempty"`
	SelectedCount      int    `json:"selectedCount"`
	FundedCount        int    `json:"fundedCount"`
	DeliveredCount     int    `json:"deliveredCount"`
	OrderCount         int    `json:"orderCount"`
}

// AdminOverview is the admin operational dashboard.
type AdminOverview struct {
	Summary         AdminSummary        `json:"summary"`
	Companies       []AdminCompanyRow   `json:"companies"`
	Campaigns       []AdminCampaignRow  `json:"campaigns"`
	PendingActions  []PendingAction     `json:"pendingActions"`
	RecentActivity  []AuditEntry        `json:"recentActivity"`
	Page            int                 `json:"page"`
	PageSize        int                 `json:"pageSize"`
	TotalCampaigns  int                 `json:"totalCampaigns"`
}

// AuditQuery filters read-only audit history.
type AuditQuery struct {
	Q        string
	CompanyID string
	Page     int
	PageSize int
}

// AuditPage is a paginated audit list.
type AuditPage struct {
	Items    []AuditEntry `json:"items"`
	Page     int          `json:"page"`
	PageSize int          `json:"pageSize"`
	Total    int          `json:"total"`
}

// AuditEntry is one append-only audit row.
type AuditEntry struct {
	ID          string `json:"id"`
	OccurredAt  string `json:"occurredAt"`
	Action      string `json:"action"`
	EntityType  string `json:"entityType"`
	EntityID    string `json:"entityId"`
	CompanyID   string `json:"companyId,omitempty"`
	CompanyName string `json:"companyName,omitempty"`
	ActorEmail  string `json:"actorEmail,omitempty"`
	Summary     string `json:"summary"`
}