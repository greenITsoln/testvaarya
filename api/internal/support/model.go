package support

// CreateInput is the shared metadata for a new issue.
type CreateInput struct {
	Category   string
	Message    string
	CampaignID string
	OrderID    string
	Name       string
	Email      string
	Phone      string
}

// AttachmentInput is one validated photo ready to store.
type AttachmentInput struct {
	ContentType string
	Body        []byte
	SHA256      string
}

// IssueSummary is the safe list row for HR and recipients.
type IssueSummary struct {
	ID          string `json:"id"`
	Reference   string `json:"reference"`
	Category    string `json:"category"`
	CategoryLabel string `json:"categoryLabel"`
	Status      string `json:"status"`
	Source      string `json:"source,omitempty"`
	CampaignRef string `json:"campaignRef,omitempty"`
	OrderRef    string `json:"orderRef,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
	ResolvedAt  string `json:"resolvedAt,omitempty"`
}

// CompanyIssues bundles HR-visible issues without employee private fields.
type CompanyIssues struct {
	MyIssues            []IssueSummary `json:"myIssues"`
	EmployeeOpenCount   int            `json:"employeeOpenCount"`
	EmployeeIssues      []IssueSummary `json:"employeeIssues"`
}

// RecipientIssues lists one recipient's own tickets.
type RecipientIssues struct {
	Issues []IssueSummary `json:"issues"`
}

// AdminListQuery filters the operational support queue.
type AdminListQuery struct {
	Q         string
	Status    string
	Category  string
	CompanyID string
	Source    string
	Page      int
	PageSize  int
}

// AdminIssuePage is a paginated admin queue.
type AdminIssuePage struct {
	Items    []AdminIssueRow `json:"items"`
	Page     int             `json:"page"`
	PageSize int             `json:"pageSize"`
	Total    int             `json:"total"`
}

// AdminIssueRow is one queue row with association labels.
type AdminIssueRow struct {
	IssueSummary
	CompanyID   string `json:"companyId,omitempty"`
	CompanyName string `json:"companyName,omitempty"`
	ContactName string `json:"contactName,omitempty"`
	ContactEmail string `json:"contactEmail,omitempty"`
	AttachmentCount int `json:"attachmentCount"`
}

// AdminIssueDetail includes private admin notes and context.
type AdminIssueDetail struct {
	AdminIssueRow
	Message           string            `json:"message"`
	OrderDeliveredAt  string            `json:"orderDeliveredAt,omitempty"`
	Context           map[string]any    `json:"context"`
	Notes             []AdminNote       `json:"notes"`
	Attachments       []AttachmentMeta  `json:"attachments"`
}

// AdminNote is a private admin note.
type AdminNote struct {
	ID        string `json:"id"`
	Body      string `json:"body"`
	CreatedAt string `json:"createdAt"`
	AdminEmail string `json:"adminEmail,omitempty"`
}

// AttachmentMeta describes a private photo without bytes.
type AttachmentMeta struct {
	ID          string `json:"id"`
	ContentType string `json:"contentType"`
	ByteSize    int64  `json:"byteSize"`
	SortOrder   int    `json:"sortOrder"`
}