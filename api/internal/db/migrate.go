package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const lockKey int64 = 5820190505

var migrationName = regexp.MustCompile(`^(\d+)_([a-z0-9_]+)\.sql$`)

// Source is one ordered migration file.
type Source struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

// Applied is one recorded migration.
type Applied struct {
	Version  int
	Name     string
	Checksum string
}

// LoadEmbedded reads the compiled migration files.
func LoadEmbedded() ([]Source, error) {
	entries, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	sources := make([]Source, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("migration file %s has an invalid name", entry.Name())
		}
		version, err := strconv.Atoi(match[1])
		if err != nil {
			return nil, err
		}
		body, err := migrationFiles.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			return nil, err
		}
		sources = append(sources, sourceFrom(version, match[2], string(body)))
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Version < sources[j].Version })
	for i, source := range sources {
		if source.Version != i+1 {
			return nil, fmt.Errorf("migration versions must be contiguous, missing %d", i+1)
		}
	}
	return sources, nil
}

func sourceFrom(version int, name, body string) Source {
	sum := sha256.Sum256([]byte(body))
	return Source{Version: version, Name: name, SQL: body, Checksum: hex.EncodeToString(sum[:])}
}

// Apply runs pending migrations in order. Each file commits once.
// A failed file rolls back and is not recorded.
func Apply(ctx context.Context, pool *pgxpool.Pool, sources []Source) error {
	sqldb := stdlib.OpenDBFromPool(pool)
	defer sqldb.Close()
	conn, err := sqldb.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, lockKey)
	}()
	for _, source := range sources {
		if err := applyOne(ctx, conn, source); err != nil {
			return fmt.Errorf("migration %d %s: %w", source.Version, source.Name, err)
		}
	}
	return nil
}

func applyOne(ctx context.Context, conn *sql.Conn, source Source) error {
	recorded, ok, err := recordedChecksum(ctx, conn, source.Version)
	if err != nil {
		return err
	}
	if ok {
		if recorded != source.Checksum {
			return fmt.Errorf("checksum mismatch")
		}
		return nil
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	if _, err := tx.ExecContext(ctx, source.SQL); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, name, checksum) VALUES ($1, $2, $3)`, source.Version, source.Name, source.Checksum); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

func recordedChecksum(ctx context.Context, conn *sql.Conn, version int) (string, bool, error) {
	var rel sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT to_regclass('public.schema_migrations')::text`).Scan(&rel); err != nil {
		return "", false, err
	}
	if !rel.Valid || rel.String == "" {
		return "", false, nil
	}
	var checksum string
	err := conn.QueryRowContext(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, version).Scan(&checksum)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return checksum, true, nil
}

// ApplyEmbedded applies the compiled migrations.
func ApplyEmbedded(ctx context.Context, pool *pgxpool.Pool) error {
	sources, err := LoadEmbedded()
	if err != nil {
		return err
	}
	return Apply(ctx, pool, sources)
}

// Status lists recorded migrations. A fresh database returns an empty list.
func Status(ctx context.Context, pool *pgxpool.Pool) ([]Applied, error) {
	var rel sql.NullString
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.schema_migrations')::text`).Scan(&rel); err != nil {
		return nil, err
	}
	if !rel.Valid || rel.String == "" {
		return nil, nil
	}
	rows, err := pool.Query(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var applied []Applied
	for rows.Next() {
		var row Applied
		if err := rows.Scan(&row.Version, &row.Name, &row.Checksum); err != nil {
			return nil, err
		}
		applied = append(applied, row)
	}
	return applied, rows.Err()
}

// VerifyCompatible requires every compiled migration to be recorded unchanged.
func VerifyCompatible(ctx context.Context, pool *pgxpool.Pool, sources []Source) error {
	applied, err := Status(ctx, pool)
	if err != nil {
		return err
	}
	byVersion := make(map[int]Applied, len(applied))
	for _, row := range applied {
		byVersion[row.Version] = row
	}
	for _, source := range sources {
		row, ok := byVersion[source.Version]
		if !ok {
			return fmt.Errorf("migration %d %s is not applied", source.Version, source.Name)
		}
		if row.Checksum != source.Checksum {
			return fmt.Errorf("migration %d %s checksum mismatch", source.Version, source.Name)
		}
	}
	return nil
}
