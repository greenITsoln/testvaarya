package company

import "varyaa/api/internal/platform"

const (
	RoleOwner  = "owner"
	RoleHR     = "hr_manager"
	RoleViewer = "viewer"
)

// These defaults are the phase rule where the scope does not spell out every action.
// Owner manages settings, team, billing, offices and branding.
// HR Manager operates offices and billing, and can read the team, but cannot change membership.
// Viewer is read-only and cannot see GSTIN or change anything.
func allow(role, action string) bool {
	switch role {
	case RoleOwner:
		return true
	case RoleHR:
		switch action {
		case "profile:read", "team:read", "office:read", "office:write", "billing:read", "billing:write", "branding:read", "file:read":
			return true
		default:
			return false
		}
	case RoleViewer:
		switch action {
		case "profile:read", "team:read", "office:read", "billing:read", "branding:read", "file:read":
			return true
		default:
			return false
		}
	default:
		return false
	}
}

func require(role, action string) error {
	if role == "" {
		return platform.ErrNotFound
	}
	if !allow(role, action) {
		return platform.ErrForbidden
	}
	return nil
}
