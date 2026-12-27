package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"varyaa/api/internal/files"
)

// ValidateMigrate checks only database-related settings needed before SQL runs.
func (c Config) ValidateMigrate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	return nil
}

// ValidateRuntime checks production-only dependencies after environment validation.
func (c Config) ValidateRuntime() error {
	if !IsDeployed(c.AppEnv) {
		return nil
	}
	root := filepath.Clean(c.FileRoot)
	if !filepath.IsAbs(root) {
		return fmt.Errorf("production FILE_ROOT must be an absolute path")
	}
	if strings.Contains(strings.ToLower(root), string(filepath.Separator)+"var"+string(filepath.Separator)+"files") {
		return fmt.Errorf("production FILE_ROOT must not use the disposable local var/files path")
	}
	if _, err := files.NewDisk(root); err != nil {
		return fmt.Errorf("production FILE_ROOT is not usable")
	}
	if c.PublicAPIOrigin == "" {
		return fmt.Errorf("PUBLIC_API_ORIGIN is required in production")
	}
	if c.PublicAPIOrigin == c.WebOrigin {
		return fmt.Errorf("PUBLIC_API_ORIGIN must be the public API origin, not the browser app origin")
	}
	return validateDeployedOriginAlignment(c)
}

func resolveFileRoot(appEnv string, getenv func(string) string) (string, error) {
	root := strings.TrimSpace(getenv("FILE_ROOT"))
	if root == "" {
		if IsDeployed(appEnv) {
			return "", fmt.Errorf("FILE_ROOT is required")
		}
		return filepath.Join("..", "var", "files"), nil
	}
	return root, nil
}

func loadPublicAPIOrigin(appEnv string, getenv func(string) string) (string, error) {
	raw := strings.TrimSpace(getenv("PUBLIC_API_ORIGIN"))
	if raw == "" {
		if IsDeployed(appEnv) {
			return "", fmt.Errorf("PUBLIC_API_ORIGIN is required")
		}
		return "", nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("PUBLIC_API_ORIGIN is invalid")
	}
	if IsDeployed(appEnv) {
		if parsed.Scheme != "https" {
			return "", fmt.Errorf("%s PUBLIC_API_ORIGIN must be https", appEnv)
		}
		host := parsed.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return "", fmt.Errorf("%s PUBLIC_API_ORIGIN must not use loopback hosts", appEnv)
		}
	} else if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("PUBLIC_API_ORIGIN is invalid")
	}
	return strings.TrimSuffix(raw, "/"), nil
}