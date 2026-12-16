package infrastructure

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"local-pr-review-test/packages/backend/src/modules/github-scan/application"
	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fakeGitHub(access, commit int, sha string) GitHub {
	return GitHub{TransportFor: func(_ context.Context, owner domain.OwnerID, id domain.CredentialID) (http.RoundTripper, error) {
		if (owner != "user" && owner != "other") || id != "cred" {
			return nil, application.ErrAccessDenied
		}
		return roundTrip(func(req *http.Request) (*http.Response, error) {
			code, body := access, `{"permissions":{"pull":true}}`
			if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "api.github.com" {
				return nil, application.ErrGitHubUnavailable
			}
			switch req.URL.EscapedPath() {
			case "/repos/acme/demo", "/repos/acme/other":
			case "/repos/acme/demo/commits/feature%2Fdemo", "/repos/acme/other/commits/feature%2Fdemo":
				code, body = commit, `{"sha":"`+sha+`"}`
			default:
				return nil, application.ErrGitHubUnavailable
			}
			if code != 200 {
				body = "private upstream details"
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
		}), nil
	}}
}

func TestGitHubErrors(t *testing.T) {
	for _, tc := range []struct {
		access, commit int
		want           error
	}{
		{403, 200, application.ErrAccessDenied},
		{404, 200, application.ErrRepositoryNotFound},
		{429, 200, application.ErrRateLimited},
		{200, 403, application.ErrAccessDenied},
		{200, 404, application.ErrCommitNotFound},
		{200, 422, application.ErrCommitNotFound},
		{200, 503, application.ErrGitHubUnavailable},
	} {
		client, err := fakeGitHub(tc.access, tc.commit, "").CheckRepositoryAccess(t.Context(), "user", "cred", domain.Repository{Owner: "acme", Name: "demo"})
		if err == nil {
			_, err = client.ResolveCommit(t.Context(), "feature/demo")
		}
		if err != tc.want {
			t.Errorf("access %d commit %d: got %v, want %v", tc.access, tc.commit, err, tc.want)
		}
	}
}

func TestAccessChecks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		header http.Header
		body   string
		want   error
	}{
		{"explicit pull permission", 200, nil, `{"permissions":{"pull":true}}`, nil},
		{"missing permissions", 200, nil, `{}`, application.ErrAccessDenied},
		{"null permissions", 200, nil, `{"permissions":null}`, application.ErrAccessDenied},
		{"missing pull", 200, nil, `{"permissions":{"push":true}}`, application.ErrAccessDenied},
		{"null pull", 200, nil, `{"permissions":{"pull":null}}`, application.ErrAccessDenied},
		{"no pull permission", 200, nil, `{"permissions":{"pull":false}}`, application.ErrAccessDenied},
		{"invalid response", 200, nil, "invalid", application.ErrGitHubUnavailable},
		{"rate limit", 403, http.Header{"Retry-After": {"10"}}, "", application.ErrRateLimited},
		{"redirect", 302, http.Header{"Location": {"https://example.com/"}}, "", application.ErrGitHubUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			github := GitHub{TransportFor: func(context.Context, domain.OwnerID, domain.CredentialID) (http.RoundTripper, error) {
				return roundTrip(func(*http.Request) (*http.Response, error) {
					calls++
					return &http.Response{StatusCode: tc.status, Header: tc.header, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				}), nil
			}}
			client, err := github.CheckRepositoryAccess(t.Context(), "user", "cred", domain.Repository{Owner: "acme", Name: "demo"})
			if err != tc.want || calls != 1 || (client == nil) != (tc.want != nil) {
				t.Fatalf("got %v in %d calls, want %v in one call", err, calls, tc.want)
			}
		})
	}
}
