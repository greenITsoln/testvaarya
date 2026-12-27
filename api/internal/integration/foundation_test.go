//go:build integration

package integration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api"
	"varyaa/api/internal/db"
	"varyaa/api/internal/directory"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/store"
	"varyaa/api/internal/testdb"
)

const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := testdb.Open(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testPool = pool
	if err := resetPublic(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := db.ApplyEmbedded(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := db.ApplyEmbedded(ctx, pool); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

func resetPublic(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS public CASCADE; CREATE SCHEMA public;`)
	return err
}

func TestRepeatedMigrationStaysSingle(t *testing.T) {
	ctx := context.Background()
	if err := db.ApplyEmbedded(ctx, testPool); err != nil {
		t.Fatal(err)
	}
	applied, err := db.Status(ctx, testPool)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := db.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != len(sources) || applied[0].Name != "foundation" {
		t.Fatalf("status %#v", applied)
	}
	var ready int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'users'`).Scan(&ready); err != nil {
		t.Fatal(err)
	}
	if ready != 1 {
		t.Fatal("users table missing after fresh migrate")
	}
}

func TestMigrationRollsBackAndRejectsChecksumChange(t *testing.T) {
	ctx := context.Background()
	err := db.Apply(ctx, testPool, []db.Source{{
		Version:  90,
		Name:     "bad",
		SQL:      "CREATE TABLE rollback_probe (id int); SELECT * FROM missing_relation;",
		Checksum: digest,
	}})
	if err == nil {
		t.Fatal("expected failed migration")
	}
	var exists bool
	if err := testPool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'rollback_probe')`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("failed migration committed its table")
	}
	var recorded int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations WHERE version = 90`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	if recorded != 0 {
		t.Fatal("failed migration was recorded")
	}
	sources, err := db.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	sources[0].Checksum = digest
	if err := db.Apply(ctx, testPool, sources); err == nil {
		t.Fatal("expected checksum mismatch")
	}
}

func TestConstraintsTenantAuditAndTransactions(t *testing.T) {
	ctx := context.Background()
	st := store.New(testPool)
	svc := directory.New(st)

	admin, err := st.InsertUser(ctx, "admin@example.com", "Ada Admin", "platform_admin")
	if err != nil {
		t.Fatal(err)
	}
	member, err := st.InsertUser(ctx, "member@example.com", "Mina Member", "none")
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.InsertUser(ctx, "Member@example.com", "Duplicate", "none")
	if !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("duplicate email %v", err)
	}
	_, err = st.InsertUser(ctx, "bad-role@example.com", "Bad", "superuser")
	if !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("invalid platform role %v", err)
	}

	before := scalar(t, `SELECT count(*) FROM companies`)
	_, err = st.RecordCompany(ctx, store.CompanyChange{LegalName: "Rollback Co", DisplayName: "Rollback Co", RequestID: " "})
	if !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("blank request id %v", err)
	}
	if scalar(t, `SELECT count(*) FROM companies`) != before {
		t.Fatal("rolled back company was committed")
	}

	north, err := svc.CreateCompany(ctx, directory.Actor{UserID: admin.ID, PlatformAdmin: true}, "Northwind Gifts", "req-north")
	if err != nil {
		t.Fatal(err)
	}
	south, err := svc.CreateCompany(ctx, directory.Actor{UserID: admin.ID, PlatformAdmin: true}, "Southwind Gifts", "req-south")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateCompany(ctx, directory.Actor{UserID: member.ID}, "Blocked Co", "req-blocked"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("member create %v", err)
	}
	if scalar(t, `SELECT count(*) FROM audit_log WHERE company_id = $1::uuid AND action = 'company.create'`, north.ID) != 1 {
		t.Fatal("missing audit row")
	}
	if scalar(t, `SELECT count(*) FROM outbox WHERE company_id = $1::uuid AND event_type = 'company.created'`, north.ID) != 1 {
		t.Fatal("missing outbox row")
	}
	var occurred time.Time
	if err := testPool.QueryRow(ctx, `SELECT occurred_at FROM audit_log WHERE company_id = $1::uuid`, north.ID).Scan(&occurred); err != nil {
		t.Fatal(err)
	}
	if platform.Business(occurred).Format("-07:00") != "+05:30" {
		t.Fatalf("presentation offset %s", platform.Business(occurred).Format(time.RFC3339))
	}
	if _, err := testPool.Exec(ctx, `UPDATE audit_log SET action = 'tamper' WHERE company_id = $1::uuid`, north.ID); err == nil {
		t.Fatal("audit update succeeded")
	}
	if _, err := testPool.Exec(ctx, `DELETE FROM audit_log WHERE company_id = $1::uuid`, north.ID); err == nil {
		t.Fatal("audit delete succeeded")
	}
	var outboxID string
	if err := testPool.QueryRow(ctx, `SELECT id::text FROM outbox WHERE company_id = $1::uuid`, north.ID).Scan(&outboxID); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE outbox SET payload = '{"password":"hunter2"}'::jsonb WHERE id = $1::uuid`, outboxID); err == nil {
		t.Fatal("outbox rewrite succeeded")
	}
	if _, err := testPool.Exec(ctx, `UPDATE outbox SET published_at = now() WHERE id = $1::uuid`, outboxID); err != nil {
		t.Fatalf("publish mark %v", err)
	}

	if err := st.InsertMembership(ctx, north.ID, member.ID, "hr_manager"); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertMembership(ctx, north.ID, member.ID, "viewer"); !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("duplicate membership %v", err)
	}
	if err := st.InsertMembership(ctx, south.ID, member.ID, "platform_admin"); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("platform role as membership %v", err)
	}
	if err := st.InsertMembership(ctx, "00000000-0000-0000-0000-000000000000", member.ID, "viewer"); !errors.Is(err, platform.ErrInvalid) {
		t.Fatalf("foreign key %v", err)
	}
	ids, err := st.ListMembershipUserIDs(ctx, south.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Fatalf("south memberships leaked %#v", ids)
	}

	visible, err := svc.ListVisibleCompanies(ctx, directory.Actor{UserID: member.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(visible) != 1 || visible[0].ID != north.ID {
		t.Fatalf("member companies %#v", visible)
	}
	all, err := svc.ListVisibleCompanies(ctx, directory.Actor{UserID: admin.ID, PlatformAdmin: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 2 {
		t.Fatalf("admin companies %#v", all)
	}

	file, err := st.RecordFile(ctx, store.FileChange{
		CompanyID:   north.ID,
		StorageKey:  "file_north_logo",
		ContentType: "image/png",
		ByteSize:    12,
		SHA256:      digest,
		CreatedBy:   member.ID,
		RequestID:   "req-file",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetFile(ctx, south.ID, file.ID); !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("cross-company file %v", err)
	}
	if _, err := st.GetFile(ctx, north.ID, file.ID); err != nil {
		t.Fatal(err)
	}
	if scalar(t, `SELECT count(*) FROM outbox WHERE company_id = $1::uuid AND event_type = 'file.recorded'`, north.ID) != 1 {
		t.Fatal("file outbox missing")
	}

	_, err = testPool.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1::uuid, $2, now() + interval '1 hour')`, member.ID, "raw-token")
	if err == nil {
		t.Fatal("short session token was stored")
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1::uuid, $2, now() + interval '1 hour')`, member.ID, digest); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO consents (user_id, consent_type, document_version) VALUES ($1::uuid, 'terms', '1')`, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO consents (user_id, consent_type, document_version) VALUES ($1::uuid, 'terms', '1')`, member.ID); err == nil {
		t.Fatal("duplicate consent was stored")
	}

	secretCo, err := st.RecordCompany(ctx, store.CompanyChange{
		LegalName:   "Secret Co",
		DisplayName: "Secret Co",
		RequestID:   "req-secret",
		Metadata:    map[string]any{"password": "hunter2", "source": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var meta string
	if err := testPool.QueryRow(ctx, `SELECT metadata::text FROM audit_log WHERE company_id = $1::uuid AND action = 'company.create'`, secretCo.ID).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(meta, "hunter2") || !strings.Contains(meta, "test") {
		t.Fatalf("audit metadata %s", meta)
	}

	found, err := st.FindUserByEmail(ctx, "ADMIN@example.com")
	if err != nil || found.ID != admin.ID {
		t.Fatalf("lookup %#v %v", found, err)
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := testPool.Exec(cancelCtx, `SELECT 1`); err == nil {
		t.Fatal("expected cancelled query to fail")
	}
}

func TestConcurrentDuplicateEmail(t *testing.T) {
	st := store.New(testPool)
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := st.InsertUser(context.Background(), "race@example.com", "Race User", "none")
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var conflicts int
	var successes int
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, platform.ErrConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("successes %d conflicts %d", successes, conflicts)
	}
}

func TestReadyzUsesDatabase(t *testing.T) {
	ctx := context.Background()
	srv := api.NewServer(api.ServerDeps{DB: testPool})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	res, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("ready %d %q", res.StatusCode, body)
	}
	live, err := http.Get(ts.URL + "/livez")
	if err != nil {
		t.Fatal(err)
	}
	live.Body.Close()
	if live.StatusCode != http.StatusOK {
		t.Fatalf("live %d", live.StatusCode)
	}

	closed, err := db.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	down := httptest.NewServer(api.NewServer(api.ServerDeps{DB: closed}).Handler)
	t.Cleanup(down.Close)
	lost, err := http.Get(down.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	lostBody, _ := io.ReadAll(lost.Body)
	lost.Body.Close()
	if lost.StatusCode != http.StatusServiceUnavailable || strings.Contains(string(lostBody), "postgres") {
		t.Fatalf("lost readiness %d %q", lost.StatusCode, lostBody)
	}
	again, err := db.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	back := httptest.NewServer(api.NewServer(api.ServerDeps{DB: again}).Handler)
	t.Cleanup(back.Close)
	recovered, err := http.Get(back.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	recovered.Body.Close()
	if recovered.StatusCode != http.StatusOK {
		t.Fatalf("recovered %d", recovered.StatusCode)
	}
}

func TestParallelMigrate(t *testing.T) {
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- db.ApplyEmbedded(context.Background(), testPool)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	sources, err := db.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if scalar(t, `SELECT count(*) FROM schema_migrations`) != len(sources) {
		t.Fatal("parallel migrate duplicated history")
	}
}

func scalar(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := testPool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
