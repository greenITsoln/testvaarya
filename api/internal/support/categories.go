package support

// Fixed Help topics from scope S16.
const (
	CategoryDamagedGift      = "damaged_gift"
	CategoryWrongGift        = "wrong_gift"
	CategoryMissingItem      = "missing_item"
	CategoryDeliveryProblem  = "delivery_problem"
	CategoryCannotLogIn      = "cannot_log_in"
	CategoryOther            = "other"
)

// StatusOpen, StatusInProgress and StatusResolved are the manual workflow states.
const (
	StatusOpen       = "open"
	StatusInProgress = "in_progress"
	StatusResolved   = "resolved"
)

// SourceHR, SourceRecipient and SourcePublic mark who opened the issue.
const (
	SourceHR        = "hr"
	SourceRecipient = "recipient"
	SourcePublic    = "public"
)

// Limits for optional evidence photos.
const (
	MaxAttachments = 5
	MaxPhotoBytes  = 2_000_000
)

var knownCategories = map[string]string{
	CategoryDamagedGift:     "Damaged gift",
	CategoryWrongGift:       "Wrong gift",
	CategoryMissingItem:     "Missing item",
	CategoryDeliveryProblem: "Delivery problem",
	CategoryCannotLogIn:     "Cannot log in",
	CategoryOther:           "Other",
}

func categoryLabel(id string) string {
	if label, ok := knownCategories[id]; ok {
		return label
	}
	return id
}

func validCategory(id string) bool {
	_, ok := knownCategories[id]
	return ok
}

func validStatus(status string) bool {
	switch status {
	case StatusOpen, StatusInProgress, StatusResolved:
		return true
	default:
		return false
	}
}