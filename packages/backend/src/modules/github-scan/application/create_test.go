package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

type fake struct {
	calls                                   []string
	accessErr, resolveErr, findErr, saveErr error
	sha                                     domain.CommitSHA
	saved                                   StoredScan
}

func (f *fake) CheckRepositoryAccess(_ context.Context, owner domain.OwnerID, cred domain.CredentialID, repo domain.Repository) (AccessibleRepository, error) {
	f.calls = append(f.calls, fmt.Sprintf("access(%s,%s,%s/%s)", owner, cred, repo.Owner, repo.Name))
	return f, f.accessErr
}

func (f *fake) ResolveCommit(_ context.Context, ref string) (domain.CommitSHA, error) {
	f.calls = append(f.calls, "resolve("+ref+")")
	return f.sha, f.resolveErr
}

func (f *fake) Find(_ context.Context, owner domain.OwnerID, key domain.IdempotencyKey) (StoredScan, bool, error) {
	f.calls = append(f.calls, fmt.Sprintf("find(%s,%s)", owner, key))
	return f.saved, f.saved.Result.ScanID != "", f.findErr
}

func (f *fake) SaveOrGet(_ context.Context, scan domain.Scan, job domain.ScanJob) (Result, error) {
	f.calls = append(f.calls, "save")
	if f.saveErr != nil {
		return Result{}, f.saveErr
	}
	f.saved = StoredScan{
		Result:     Result{ScanID: scan.ID(), ScanJobID: job.ID(), Status: scan.Status(), CommitSHA: scan.Target().CommitSHA},
		Repository: scan.Target().Repository,
	}
	return f.saved.Result, nil
}

func input() Input {
	return Input{RepositoryURL: "https://github.com/acme/demo", Ref: "main", CredentialID: "cred", IdempotencyKey: "key"}
}

const access = "access(user,cred,acme/demo)"
const resolve = access + " resolve(main)"
const find = resolve + " find(user,key)"

func TestCreateAndReplay(t *testing.T) {
	f := &fake{sha: "abc123"}
	create := CreateGithubScan{GitHub: f, Store: f}
	got, err := create.Execute(t.Context(), "user", input())
	if err != nil || got.ScanID == "" || got.ScanJobID == "" || got.Status != "pending" || got.CommitSHA != "abc123" ||
		strings.Join(f.calls, " ") != find+" save" {
		t.Fatalf("result = %+v, err = %v, calls = %v", got, err, f.calls)
	}
	f.calls = nil
	f.sha = "def456"
	again, err := create.Execute(t.Context(), "user", input())
	if err != nil || got != again || strings.Join(f.calls, " ") != find {
		t.Fatalf("replay = %+v, err = %v, calls = %v", again, err, f.calls)
	}
	f.accessErr = ErrAccessDenied
	if _, err := create.Execute(t.Context(), "user", input()); err != ErrAccessDenied {
		t.Fatal("replay bypassed revoked access")
	}
}

func TestReplayRequiresSameRepository(t *testing.T) {
	f := &fake{sha: "abc123"}
	create := CreateGithubScan{GitHub: f, Store: f}
	first, err := create.Execute(t.Context(), "user", input())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"acme/other", "other/demo"} {
		in := input()
		in.RepositoryURL = "https://github.com/" + path
		got, err := create.Execute(t.Context(), "user", in)
		if err != ErrIdempotencyConflict || got != (Result{}) {
			t.Fatal("expected a cross-repository conflict with no scan metadata")
		}
	}
	in := input()
	in.RepositoryURL = "https://github.com/ACME/Demo.git"
	in.Ref = "release"
	f.sha = "def456"
	got, err := create.Execute(t.Context(), "user", in)
	if err != nil || got != first {
		t.Fatalf("same repository should replay the original scan, err = %v", err)
	}
}

func TestFailureBoundaries(t *testing.T) {
	private := errors.New("private upstream details")
	for _, tc := range []struct {
		name  string
		f     fake
		want  error
		calls string
	}{
		{"denied", fake{accessErr: fmt.Errorf("%w: %v", ErrAccessDenied, private)}, ErrAccessDenied, access},
		{"unknown", fake{accessErr: private}, ErrGitHubUnavailable, access},
		{"missing", fake{resolveErr: ErrCommitNotFound}, ErrCommitNotFound, resolve},
		{"empty", fake{}, ErrCommitNotFound, resolve},
		{"unresolved ref", fake{sha: "main"}, ErrGitHubUnavailable, resolve},
		{"rate limit", fake{resolveErr: ErrRateLimited}, ErrRateLimited, resolve},
		{"find", fake{sha: "abc123", findErr: private}, ErrPersistence, find},
		{"save", fake{sha: "abc123", saveErr: private}, ErrPersistence, find + " save"},
		{"concurrent conflict", fake{sha: "abc123", saveErr: fmt.Errorf("%w: %v", ErrIdempotencyConflict, private)}, ErrIdempotencyConflict, find + " save"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &tc.f
			got, err := (CreateGithubScan{GitHub: f, Store: f}).Execute(t.Context(), "user", input())
			if got != (Result{}) || err != tc.want || strings.Join(f.calls, " ") != tc.calls {
				t.Fatalf("result = %+v, err = %v, calls = %v", got, err, f.calls)
			}
		})
	}
}

func TestInvalidInputMakesNoCalls(t *testing.T) {
	for _, field := range []string{"owner", "url", "ref", "credential", "key"} {
		in, owner := input(), domain.OwnerID("user")
		switch field {
		case "owner":
			owner = ""
		case "url":
			in.RepositoryURL = "bad"
		case "ref":
			in.Ref = " "
		case "credential":
			in.CredentialID = ""
		case "key":
			in.IdempotencyKey = " "
		}
		f := &fake{}
		_, err := (CreateGithubScan{GitHub: f, Store: f}).Execute(t.Context(), owner, in)
		if err != domain.ErrInvalidInput || len(f.calls) != 0 {
			t.Errorf("invalid %s: err = %v, calls = %v", field, err, f.calls)
		}
	}
}
