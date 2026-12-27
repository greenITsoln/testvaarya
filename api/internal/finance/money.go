package finance

import (
	"math"
)

// Terms are explicit integer inputs. Callers must not pass a missing charge as zero
// unless that zero was intentionally configured.
type Terms struct {
	GiftSubtotalPaise int64
	DeliveryPaise     int64
	RateBps           int
	DeliveryTaxable   bool
}

// Result is the paise breakdown for one quotation.
type Result struct {
	GiftSubtotalPaise int64
	DeliveryPaise     int64
	TaxablePaise      int64
	RateBps           int
	TaxPaise          int64
	TotalPaise        int64
}

// Quote applies the configured rate to the resolved gift subtotal and delivery.
// Rounding is half away from zero on the paise remainder of amount * rateBps / 10000.
// Binary floating point is not used.
func Calculate(terms Terms) (Result, error) {
	if terms.GiftSubtotalPaise < 0 || terms.DeliveryPaise < 0 || terms.RateBps < 0 {
		return Result{}, errNegative
	}
	if terms.RateBps > 10000 {
		return Result{}, errRate
	}
	gift, err := addPaise(0, terms.GiftSubtotalPaise)
	if err != nil {
		return Result{}, err
	}
	delivery, err := addPaise(0, terms.DeliveryPaise)
	if err != nil {
		return Result{}, err
	}
	taxable := gift
	if terms.DeliveryTaxable {
		taxable, err = addPaise(gift, delivery)
		if err != nil {
			return Result{}, err
		}
	}
	tax, err := halfUp(taxable, int64(terms.RateBps))
	if err != nil {
		return Result{}, err
	}
	total, err := addPaise(gift, delivery)
	if err != nil {
		return Result{}, err
	}
	total, err = addPaise(total, tax)
	if err != nil {
		return Result{}, err
	}
	return Result{
		GiftSubtotalPaise: gift,
		DeliveryPaise:     delivery,
		TaxablePaise:      taxable,
		RateBps:           terms.RateBps,
		TaxPaise:          tax,
		TotalPaise:        total,
	}, nil
}

// SumPaise adds resolved recipient budgets. It rejects negatives and overflow.
func SumPaise(amounts []int64) (int64, error) {
	var total int64
	for _, amount := range amounts {
		next, err := addPaise(total, amount)
		if err != nil {
			return 0, err
		}
		total = next
	}
	return total, nil
}

func addPaise(left, right int64) (int64, error) {
	if left < 0 || right < 0 {
		return 0, errNegative
	}
	if right > 0 && left > math.MaxInt64-right {
		return 0, errOverflow
	}
	return left + right, nil
}

func halfUp(amount, bps int64) (int64, error) {
	if amount < 0 || bps < 0 {
		return 0, errNegative
	}
	if bps == 0 || amount == 0 {
		return 0, nil
	}
	if amount > (math.MaxInt64-5000)/bps {
		return 0, errOverflow
	}
	return (amount*bps + 5000) / 10000, nil
}
