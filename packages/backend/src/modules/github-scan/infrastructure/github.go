package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"local-pr-review-test/packages/backend/src/modules/github-scan/application"
	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

type GitHub struct {
	// The identity service supplies a transport authenticated for this owner only.
	// It returns application.ErrAccessDenied for unknown or inaccessible credentials.
	TransportFor func(context.Context, domain.OwnerID, domain.CredentialID) (http.RoundTripper, error)
}

type githubRepository struct {
	client   http.Client
	endpoint string
}

func (g GitHub) CheckRepositoryAccess(ctx context.Context, owner domain.OwnerID, id domain.CredentialID, repo domain.Repository) (application.AccessibleRepository, error) {
	transport, err := g.TransportFor(ctx, owner, id)
	if errors.Is(err, application.ErrAccessDenied) {
		return nil, application.ErrAccessDenied
	}
	if err != nil || transport == nil {
		return nil, application.ErrGitHubUnavailable
	}
	r := &githubRepository{
		client: http.Client{
			Transport:     transport,
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		endpoint: "https://api.github.com/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name),
	}
	body, err := r.get(ctx, "", application.ErrRepositoryNotFound)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var info struct {
		Permissions *struct {
			Pull *bool `json:"pull"`
		} `json:"permissions"`
	}
	if err := json.NewDecoder(body).Decode(&info); err != nil {
		return nil, application.ErrGitHubUnavailable
	}
	if info.Permissions != nil && info.Permissions.Pull != nil && !*info.Permissions.Pull {
		return nil, application.ErrAccessDenied
	}
	return r, nil
}

func (r *githubRepository) ResolveCommit(ctx context.Context, ref string) (domain.CommitSHA, error) {
	body, err := r.get(ctx, "/commits/"+url.PathEscape(ref), application.ErrCommitNotFound)
	if err != nil {
		return "", err
	}
	defer body.Close()
	var commit struct {
		SHA domain.CommitSHA `json:"sha"`
	}
	if err := json.NewDecoder(body).Decode(&commit); err != nil || commit.SHA == "" {
		return "", application.ErrGitHubUnavailable
	}
	return commit.SHA, nil
}

func (r *githubRepository) get(ctx context.Context, path string, missing error) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.endpoint+path, nil)
	if err != nil {
		return nil, application.ErrGitHubUnavailable
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := r.client.Do(req)
	if err != nil {
		return nil, application.ErrGitHubUnavailable
	}
	if res.StatusCode == http.StatusOK {
		return res.Body, nil
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusForbidden:
		if res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != "" {
			return nil, application.ErrRateLimited
		}
		return nil, application.ErrAccessDenied
	case http.StatusUnauthorized:
		return nil, application.ErrAccessDenied
	case http.StatusNotFound, http.StatusUnprocessableEntity:
		return nil, missing
	case http.StatusTooManyRequests:
		return nil, application.ErrRateLimited
	default:
		return nil, application.ErrGitHubUnavailable
	}
}
