package deploy_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProductionDockerfile(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, needle := range []string{
		"AS build",
		"FROM alpine",
		"USER varyaa",
		"ENTRYPOINT",
		"HEALTHCHECK",
		"/livez",
		"CGO_ENABLED=0",
	} {
		if !strings.Contains(text, needle) {
			t.Fatalf("Dockerfile missing %q", needle)
		}
	}
	if strings.Contains(text, "go run") {
		t.Fatal("production image must not use go run")
	}
}

func TestDockerignoreBlocksSecrets(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", ".dockerignore"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, needle := range []string{".env", "*_test.go", "var/"} {
		if !strings.Contains(text, needle) {
			t.Fatalf(".dockerignore missing %q", needle)
		}
	}
}

func TestRailwayConfig(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "railway.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, needle := range []string{"/livez", "migrate", "dockerfile"} {
		if !strings.Contains(strings.ToLower(text), needle) {
			t.Fatalf("railway.toml missing %q", needle)
		}
	}
}

func TestMigrationAdvisoryLockDocumented(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join("..", "..", "internal", "db", "migrate.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "pg_advisory_lock") || !strings.Contains(string(body), "5820190505") {
		t.Fatal("migrate.go must document advisory lock key for operators")
	}
}