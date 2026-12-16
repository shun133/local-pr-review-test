package infrastructure

import (
	"context"
	"crypto/rand"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"local-pr-review-test/packages/backend/src/modules/github-scan/application"
	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

func testStore(t *testing.T) Postgres {
	t.Helper()
	dsn := os.Getenv("GS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set GS_TEST_DATABASE_URL to an isolated PostgreSQL test database")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid test database URL")
	}
	schema := "gs_" + strings.ToLower(rand.Text())
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal("open test database failed")
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	ddl, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(ddl)); err != nil {
		t.Fatal(err)
	}
	return Postgres{DB: db}
}

func checkCounts(t *testing.T, db *sql.DB, want int) {
	t.Helper()
	var scans, jobs int
	err := db.QueryRow("SELECT (SELECT count(*) FROM scans), (SELECT count(*) FROM scan_jobs)").Scan(&scans, &jobs)
	if err != nil || scans != want || jobs != want {
		t.Fatalf("scans=%d jobs=%d, want %d each, err=%v", scans, jobs, want, err)
	}
}

func request() application.Input {
	return application.Input{RepositoryURL: "https://github.com/acme/demo", Ref: "feature/demo", CredentialID: "cred", IdempotencyKey: "key", Name: "Weekly audit"}
}

func TestIntegrationCreate(t *testing.T) {
	store := testStore(t)
	create := application.CreateGithubScan{GitHub: fakeGitHub(200, 200, "abc123"), Store: store}
	first, err := create.Execute(t.Context(), "user", request())
	if err != nil || first.Status != "pending" || first.CommitSHA != "abc123" {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	var matches bool
	err = store.DB.QueryRow(`
		SELECT EXISTS(SELECT 1 FROM scans s JOIN scan_jobs j ON j.scan_id=s.id
			WHERE s.id=$1 AND j.id=$2 AND s.status='pending' AND j.status='queued'
			AND s.commit_sha='abc123' AND s.ref='feature/demo' AND s.credential_id='cred'
			AND s.repository_owner='acme' AND s.repository_name='demo' AND s.name='Weekly audit'
			AND s.source='github' AND s.owner_id='user' AND s.idempotency_key='key')`,
		first.ScanID, first.ScanJobID).Scan(&matches)
	if err != nil || !matches {
		t.Fatalf("persisted pair mismatch: %v", err)
	}
	create.GitHub = fakeGitHub(200, 200, "def456")
	again, err := create.Execute(t.Context(), "user", request())
	if err != nil || again != first {
		t.Fatalf("replay = %+v, err = %v", again, err)
	}
	mismatch := request()
	mismatch.RepositoryURL = "https://github.com/acme/other"
	if got, err := create.Execute(t.Context(), "user", mismatch); err != application.ErrIdempotencyConflict || got != (application.Result{}) {
		t.Fatal("expected a cross-repository conflict with no scan metadata")
	}
	checkCounts(t, store.DB, 1)
	other, err := create.Execute(t.Context(), "other", request())
	if err != nil || other.ScanID == first.ScanID || other.ScanJobID == first.ScanJobID || other.CommitSHA != "def456" {
		t.Fatalf("other owner = %+v, err = %v", other, err)
	}
	checkCounts(t, store.DB, 2)
}

func TestIntegrationFailures(t *testing.T) {
	store := testStore(t)
	for _, tc := range []struct {
		github GitHub
		want   error
	}{
		{fakeGitHub(403, 200, "abc123"), application.ErrAccessDenied},
		{fakeGitHub(200, 404, ""), application.ErrCommitNotFound},
		{fakeGitHub(200, 200, "main"), application.ErrGitHubUnavailable},
	} {
		create := application.CreateGithubScan{GitHub: tc.github, Store: store}
		if _, err := create.Execute(t.Context(), "user", request()); err != tc.want {
			t.Fatalf("got %v want %v", err, tc.want)
		}
		checkCounts(t, store.DB, 0)
	}

	// Force the second write to fail after the scan has been inserted.
	if _, err := store.DB.Exec("ALTER TABLE scan_jobs ADD CONSTRAINT reject_job CHECK (false)"); err != nil {
		t.Fatal(err)
	}
	create := application.CreateGithubScan{GitHub: fakeGitHub(200, 200, "abc123"), Store: store}
	if _, err := create.Execute(t.Context(), "user", request()); err != application.ErrPersistence {
		t.Fatalf("got %v", err)
	}
	checkCounts(t, store.DB, 0)
	if _, err := store.DB.Exec("ALTER TABLE scan_jobs DROP CONSTRAINT reject_job"); err != nil {
		t.Fatal(err)
	}
	if _, err := create.Execute(t.Context(), "user", request()); err != nil {
		t.Fatal(err)
	}
	checkCounts(t, store.DB, 1)
}

// Hold writes until every caller has observed the same missing key.
type barrierStore struct {
	Postgres
	ready   chan struct{}
	release chan struct{}
}

func (s barrierStore) Find(ctx context.Context, owner domain.OwnerID, key domain.IdempotencyKey) (application.StoredScan, bool, error) {
	result, found, err := s.Postgres.Find(ctx, owner, key)
	s.ready <- struct{}{}
	select {
	case <-s.release:
		return result, found, err
	case <-ctx.Done():
		return application.StoredScan{}, false, ctx.Err()
	}
}

func TestConcurrentCreation(t *testing.T) {
	t.Run("same repository", func(t *testing.T) { testConcurrentCreation(t, false) })
	t.Run("different repositories", func(t *testing.T) { testConcurrentCreation(t, true) })
}

func testConcurrentCreation(t *testing.T, mixed bool) {
	const n = 16
	store := barrierStore{testStore(t), make(chan struct{}, n), make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	type outcome struct {
		repo   string
		result application.Result
		err    error
	}
	results := make(chan outcome, n)
	for i := range n {
		go func() {
			in := request()
			repo := "demo"
			if mixed && i%2 == 1 {
				repo = "other"
				in.RepositoryURL = "https://github.com/acme/other"
			}
			sha := []string{"abc123", "def456"}[i%2]
			create := application.CreateGithubScan{GitHub: fakeGitHub(200, 200, sha), Store: store}
			got, err := create.Execute(ctx, "user", in)
			results <- outcome{repo, got, err}
		}()
	}
	for range n {
		select {
		case <-store.ready:
		case <-ctx.Done():
			t.Fatal("timeout waiting for concurrent reads")
		}
	}
	close(store.release)
	var outcomes []outcome
	for range n {
		outcomes = append(outcomes, <-results)
	}
	checkCounts(t, store.DB, 1)
	saved, found, err := store.Postgres.Find(ctx, "user", "key")
	if err != nil || !found || saved.Repository.Owner != "acme" || saved.Result.ScanID == "" || saved.Result.ScanJobID == "" {
		t.Fatalf("missing persisted scan and job, err = %v", err)
	}
	if saved.Repository.Name != "demo" && !(mixed && saved.Repository.Name == "other") {
		t.Fatal("unexpected persisted repository")
	}
	for i, got := range outcomes {
		if got.repo != saved.Repository.Name {
			if got.err != application.ErrIdempotencyConflict || got.result != (application.Result{}) {
				t.Errorf("caller %d: expected conflict with no scan metadata", i)
			}
		} else if got.err != nil || got.result != saved.Result {
			t.Errorf("caller %d: expected original result, err = %v", i, got.err)
		}
	}
}
