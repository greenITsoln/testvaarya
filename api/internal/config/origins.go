package config

import (
	"fmt"
	"net/url"
	"strings"
)

func parseTrustedWebOrigins(primary string, getenv func(string) string) ([]string, error) {
	seen := map[string]bool{primary: true}
	list := []string{primary}
	raw := strings.TrimSpace(getenv("TRUSTED_WEB_ORIGINS"))
	if raw == "" {
		return list, nil
	}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if seen[part] {
			continue
		}
		parsed, err := url.Parse(part)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, fmt.Errorf("TRUSTED_WEB_ORIGINS contains an invalid origin")
		}
		seen[part] = true
		list = append(list, strings.TrimSuffix(part, "/"))
	}
	return list, nil
}

func hostFromOrigin(origin string) string {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// registrableDomain returns a conservative registrable-domain label for apex matching.
// Single-label hosts (localhost) return themselves.
func registrableDomain(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return ""
	}
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return host
	}
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		return host
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

func validateDeployedOriginAlignment(c Config) error {
	if !IsDeployed(c.AppEnv) {
		return nil
	}
	if c.PublicAPIOrigin == "" {
		return fmt.Errorf("PUBLIC_API_ORIGIN is required")
	}
	webHost := hostFromOrigin(c.WebOrigin)
	apiHost := hostFromOrigin(c.PublicAPIOrigin)
	if webHost == "" || apiHost == "" {
		return fmt.Errorf("WEB_ORIGIN and PUBLIC_API_ORIGIN must be valid https origins")
	}
	if webHost == apiHost {
		return fmt.Errorf("PUBLIC_API_ORIGIN must be a distinct API host under the same site")
	}
	if registrableDomain(webHost) != registrableDomain(apiHost) {
		return fmt.Errorf("WEB_ORIGIN and PUBLIC_API_ORIGIN must share the same registrable domain")
	}
	for _, trusted := range c.TrustedWebOrigins {
		th := hostFromOrigin(trusted)
		if th != "" && registrableDomain(th) != registrableDomain(webHost) {
			return fmt.Errorf("TRUSTED_WEB_ORIGINS must stay on the same registrable domain as WEB_ORIGIN")
		}
	}
	return nil
}