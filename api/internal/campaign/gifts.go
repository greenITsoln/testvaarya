package campaign

// Gift is one catalogue product visible to HR for a campaign band.
type Gift struct {
	ID       string
	BandID   string
	Active   bool
	InStock  bool
	Excluded bool
	VariantN int
}

// EligibleProduct reports whether the product can be chosen in its exact band.
func EligibleProduct(gift Gift) bool {
	return gift.Active && gift.InStock && !gift.Excluded && gift.BandID != ""
}

// EligibleCount counts distinct products. Variants never add another gift.
func EligibleCount(gifts []Gift, bandID string) int {
	count := 0
	seen := map[string]struct{}{}
	for _, gift := range gifts {
		if gift.BandID != bandID || !EligibleProduct(gift) {
			continue
		}
		if _, ok := seen[gift.ID]; ok {
			continue
		}
		seen[gift.ID] = struct{}{}
		count++
	}
	return count
}

// BandMeetsMinimum is the two-gift rule for one assigned band.
func BandMeetsMinimum(gifts []Gift, bandID string) bool {
	return EligibleCount(gifts, bandID) >= 2
}
