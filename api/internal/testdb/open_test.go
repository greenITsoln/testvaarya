package testdb_test

import (
	"testing"

	"varyaa/api/internal/testdb"
)

func TestValidateDisposableDatabase(t *testing.T) {
	const local = "postgresql://varyaa:varyaa_local@localhost:5432/varyaa_test"
	if err := testdb.Validate("test", local); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		env string
		url string
	}{
		"development": {env: "development", url: local},
		"empty":       {env: "test", url: ""},
		"dev db":      {env: "test", url: "postgresql://varyaa:varyaa_local@localhost:5432/varyaa"},
		"remote":      {env: "test", url: "postgresql://varyaa:varyaa_local@db.internal:5432/varyaa_test"},
		"query":       {env: "test", url: local + "?sslmode=disable"},
		"postgres":    {env: "test", url: "postgresql://varyaa:varyaa_local@127.0.0.1:5432/postgres"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if err := testdb.Validate(tc.env, tc.url); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}
