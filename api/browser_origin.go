package api

// BrowserOrigins is the allowlist for credentialed browser Origin headers.
type BrowserOrigins struct {
	trusted map[string]struct{}
}

func NewBrowserOrigins(origins []string) BrowserOrigins {
	set := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		if origin == "" {
			continue
		}
		set[origin] = struct{}{}
	}
	return BrowserOrigins{trusted: set}
}

func (b BrowserOrigins) Allows(origin string) bool {
	if origin == "" {
		return true
	}
	_, ok := b.trusted[origin]
	return ok
}

func (b BrowserOrigins) List() []string {
	out := make([]string, 0, len(b.trusted))
	for origin := range b.trusted {
		out = append(out, origin)
	}
	return out
}