package testdb

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/db"
)

// Validate checks a disposable local test database URL.
// It never reads DATABASE_URL.
func Validate(appEnv, testURL string) error {
	if appEnv != "test" {
		return fmt.Errorf("APP_ENV=test is required")
	}
	if testURL == "" {
		return fmt.Errorf("TEST_DATABASE_URL is required")
	}
	parsed, err := url.Parse(testURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return fmt.Errorf("TEST_DATABASE_URL is invalid")
	}
	host := parsed.Hostname()
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return fmt.Errorf("refusing non-local test database")
	}
	if parsed.RawQuery != "" {
		return fmt.Errorf("TEST_DATABASE_URL must not include query parameters")
	}
	name := strings.TrimPrefix(parsed.Path, "/")
	if name == "varyaa" || name == "postgres" || !strings.HasSuffix(name, "_test") {
		return fmt.Errorf("refusing non-disposable database")
	}
	return nil
}

// Open connects to TEST_DATABASE_URL after Validate succeeds.
func Open(ctx context.Context) (*pgxpool.Pool, error) {
	raw := os.Getenv("TEST_DATABASE_URL")
	if err := Validate(os.Getenv("APP_ENV"), raw); err != nil {
		return nil, err
	}
	return db.Connect(ctx, raw)
}
