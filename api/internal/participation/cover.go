package participation

// entitlement is one funded unclaimed amount used to test a settlement boundary.
type entitlement struct {
	ID     string
	Amount int64
}

// cover returns the entitlements consumed by an exact paise amount.
// A split of one entitlement is not a valid settlement.
func cover(rows []entitlement, amount int64) ([]string, bool) {
	if amount < 0 {
		return nil, false
	}
	var ids []string
	left := amount
	for _, row := range rows {
		if left == 0 {
			break
		}
		if row.Amount <= 0 || left < row.Amount {
			return nil, false
		}
		ids = append(ids, row.ID)
		left -= row.Amount
	}
	return ids, left == 0
}
