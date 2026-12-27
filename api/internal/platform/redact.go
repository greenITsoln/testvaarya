package platform

import (
	"log/slog"
	"regexp"
	"strings"
)

var sensitiveKeys = map[string]struct{}{
	"password":      {},
	"otp":           {},
	"totp":          {},
	"otpauth":       {},
	"recovery":      {},
	"recovery_code": {},
	"pepper":        {},
	"token":         {},
	"csrf":          {},
	"authorization": {},
	"secret":        {},
	"cookie":        {},
	"database_url":  {},
	"address":       {},
	"pan":           {},
	"account":       {},
	"cvv":           {},
	"pin":           {},
}

var postgresURL = regexp.MustCompile(`(?i)(postgres(?:ql)?://)[^:\s/]+:[^@\s]+@`)

// RedactString hides credentials embedded in connection URLs.
func RedactString(value string) string {
	return postgresURL.ReplaceAllString(value, "${1}redacted:redacted@")
}

// Metadata returns a copy safe to store in audit records.
func Metadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		if _, secret := sensitiveKeys[strings.ToLower(key)]; secret {
			continue
		}
		out[key] = cleanValue(value)
	}
	return out
}

func cleanValue(value any) any {
	switch typed := value.(type) {
	case string:
		return RedactString(typed)
	case map[string]any:
		return Metadata(typed)
	case []any:
		next := make([]any, len(typed))
		for i, item := range typed {
			next[i] = cleanValue(item)
		}
		return next
	default:
		return value
	}
}

// ReplaceAttr drops sensitive log fields and connection passwords.
func ReplaceAttr(_ []string, attr slog.Attr) slog.Attr {
	if _, secret := sensitiveKeys[strings.ToLower(attr.Key)]; secret {
		attr.Value = slog.StringValue("[redacted]")
		return attr
	}
	if attr.Value.Kind() == slog.KindString {
		attr.Value = slog.StringValue(RedactString(attr.Value.String()))
	}
	return attr
}
