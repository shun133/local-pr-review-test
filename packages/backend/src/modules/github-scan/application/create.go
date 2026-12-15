package application

import (
	"context"
	"errors"

	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

var (
	ErrAccessDenied       = errors.New("repository_access_denied")
	ErrRepositoryNotFound = errors.New("repository_not_found")
	ErrCommitNotFound     = errors.New("commit_not_found")
	ErrRateLimited        = errors.New("github_rate_limited")
	ErrGitHubUnavailable  = errors.New("github_unavailable")
	ErrPersistence        = errors.New("scan_persistence_failed")
)

type Input struct {
	RepositoryURL  string                `json:"repositoryUrl"`
	Ref            string                `json:"ref"`
	CredentialID   domain.CredentialID   `json:"credentialId"`
	IdempotencyKey domain.IdempotencyKey `json:"idempotencyKey"`
	Name           string                `json:"name,omitempty"`
}

type Result struct {
	ScanID    domain.ScanID    `json:"scanId"`
	ScanJobID domain.JobID     `json:"scanJobId"`
	Status    string           `json:"status"`
	CommitSHA domain.CommitSHA `json:"commitSha"`
}

// GitHub checks the owner's credential before returning a repository-scoped client.
type GitHub interface {
	CheckRepositoryAccess(context.Context, domain.OwnerID, domain.CredentialID, domain.Repository) (AccessibleRepository, error)
}

type AccessibleRepository interface {
	ResolveCommit(ctx context.Context, ref string) (domain.CommitSHA, error)
}

type Store interface {
	Find(context.Context, domain.OwnerID, domain.IdempotencyKey) (Result, bool, error)
	// SaveOrGet commits both records atomically or returns the concurrent winner.
	SaveOrGet(context.Context, domain.Scan, domain.ScanJob) (Result, error)
}

type CreateGithubScan struct {
	GitHub GitHub
	Store  Store
}

// Execute takes the authenticated owner separately from caller-supplied input.
func (c CreateGithubScan) Execute(ctx context.Context, owner domain.OwnerID, in Input) (Result, error) {
	repo, err := domain.ParseRepository(in.RepositoryURL, in.Ref)
	if err != nil || domain.ValidateRequest(owner, in.IdempotencyKey, in.CredentialID) != nil {
		return Result{}, domain.ErrInvalidInput
	}

	client, err := c.GitHub.CheckRepositoryAccess(ctx, owner, in.CredentialID, repo)
	if err != nil {
		return Result{}, githubError(err)
	}
	sha, err := client.ResolveCommit(ctx, repo.Ref)
	if err != nil {
		return Result{}, githubError(err)
	}
	if sha == "" {
		return Result{}, ErrCommitNotFound
	}
	if !sha.Valid() {
		return Result{}, ErrGitHubUnavailable
	}

	result, found, err := c.Store.Find(ctx, owner, in.IdempotencyKey)
	if err != nil {
		return Result{}, ErrPersistence
	}
	if found {
		return result, nil
	}

	target := domain.GitHubScanTarget{Repository: repo, CommitSHA: sha}
	scan, job, err := domain.NewScan(owner, in.IdempotencyKey, in.CredentialID, in.Name, target)
	if err != nil {
		return Result{}, err
	}
	result, err = c.Store.SaveOrGet(ctx, scan, job)
	if err != nil {
		return Result{}, ErrPersistence
	}
	return result, nil
}

// Never expose upstream error text, even when it wraps a recognized code.
func githubError(err error) error {
	for _, code := range []error{ErrAccessDenied, ErrRepositoryNotFound, ErrCommitNotFound, ErrRateLimited} {
		if errors.Is(err, code) {
			return code
		}
	}
	return ErrGitHubUnavailable
}
