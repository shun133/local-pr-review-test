package domain

import "testing"

func TestParseRepository(t *testing.T) {
	got, err := ParseRepository("https://github.com/acme/demo.git/", "feature/demo")
	if err != nil || got != (Repository{Owner: "acme", Name: "demo", Ref: "feature/demo"}) {
		t.Fatalf("repository = %+v, err = %v", got, err)
	}
	for _, tc := range [][2]string{
		{"https://example.com/acme/demo", "main"},
		{"https://github.com/acme/demo?x=1", "main"},
		{"https://user@github.com/acme/demo", "main"},
		{"https://github.com/acme/..", "main"},
		{"https://github.com/acme/demo", ""},
		{"https://github.com/acme/demo", "a/../b"},
		{"https://github.com/acme/demo", "branch name"},
	} {
		if _, err := ParseRepository(tc[0], tc[1]); err != ErrInvalidInput {
			t.Errorf("expected invalid input, got %v", err)
		}
	}
}

func TestNewScan(t *testing.T) {
	target := GitHubScanTarget{Repository: Repository{Owner: "acme", Name: "demo", Ref: "main"}, CommitSHA: "abc123"}
	scan, job, err := NewScan("user", "key", "cred", "", target)
	if err != nil || scan.ID() == "" || scan.OwnerID() != "user" || scan.Key() != "key" ||
		scan.Status() != "pending" || scan.CredentialID() != "cred" || scan.Name() != "acme/demo" ||
		scan.Target() != target || scan.Source() != "github" {
		t.Fatalf("invalid scan, err = %v", err)
	}
	if job.ID() == "" || job.ScanID() != scan.ID() || job.Status() != "queued" {
		t.Fatal("expected queued job for new scan")
	}
	for _, sha := range []CommitSHA{"", "main", "refs/heads/demo"} {
		target.CommitSHA = sha
		if _, _, err := NewScan("user", "key", "cred", "", target); err != ErrInvalidCommit {
			t.Errorf("expected invalid commit, got %v", err)
		}
	}
}
