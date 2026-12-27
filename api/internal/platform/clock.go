package platform

import (
	"time"
	_ "time/tzdata"
)

// BusinessLocation is the presentation zone for business-facing dates.
var BusinessLocation = mustBusinessLocation()

func mustBusinessLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		panic(err)
	}
	return loc
}

// Business converts an instant for Asia/Kolkata presentation. Storage stays UTC.
func Business(t time.Time) time.Time {
	return t.In(BusinessLocation)
}
