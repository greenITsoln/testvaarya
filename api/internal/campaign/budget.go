package campaign

// Band is an active catalogue budget amount in paise.
type Band struct {
	ID     string
	Label  string
	Amount int64
	Active bool
}

// Sources is the budget evidence for one recipient.
// Precedence is override, imported default, group, then campaign default.
// ExcludeImported drops the imported default without changing the master record.
type Sources struct {
	Override        *Band
	Imported        *Band
	Group           *Band
	Campaign        *Band
	ExcludeImported bool
}

// ResolvedBudget is the band that applies and where it came from.
type ResolvedBudget struct {
	Band   Band
	Source string
	OK     bool
}

// Resolve applies campaign budget precedence.
func Resolve(src Sources) ResolvedBudget {
	if src.Override != nil {
		return usable(*src.Override, "override")
	}
	if !src.ExcludeImported && src.Imported != nil {
		return usable(*src.Imported, "imported")
	}
	if src.Group != nil {
		return usable(*src.Group, "group")
	}
	if src.Campaign != nil {
		return usable(*src.Campaign, "campaign")
	}
	return ResolvedBudget{}
}

func usable(band Band, source string) ResolvedBudget {
	if !band.Active || band.Amount <= 0 || band.ID == "" {
		return ResolvedBudget{Source: source}
	}
	return ResolvedBudget{Band: band, Source: source, OK: true}
}

// SubtotalPaise sums resolved amounts. Missing assignments are omitted.
func SubtotalPaise(rows []ResolvedBudget) int64 {
	var total int64
	for _, row := range rows {
		if row.OK {
			total += row.Band.Amount
		}
	}
	return total
}
