package domain

import (
	"crypto/rand"
	"errors"
	"regexp"
	"strings"
	"unicode"
)

type OwnerID string
type CredentialID string
type IdempotencyKey string
type ScanID string
type JobID string
type CommitSHA string

var (
	ErrInvalidInput  = errors.New("invalid_input")
	ErrInvalidCommit = errors.New("invalid_commit")
	repositoryURL    = regexp.MustCompile(`^(?i:https://github\.com)/([a-zA-Z0-9-]+)/([a-zA-Z0-9._-]+)/?$`)
	commitSHA        = regexp.MustCompile(`^[a-fA-F0-9]{6,40}$`)
)

type Repository struct {
	Owner string
	Name  string
	Ref   string
}

// SameRepository compares GitHub repository identity while ignoring the ref.
// GitHub owner and repository names are case-insensitive.
func (r Repository) SameRepository(other Repository) bool {
	return strings.EqualFold(r.Owner, other.Owner) && strings.EqualFold(r.Name, other.Name)
}

func ParseRepository(rawURL, ref string) (Repository, error) {
	m := repositoryURL.FindStringSubmatch(rawURL)
	if m == nil || ref == "" || strings.IndexFunc(ref, unicode.IsSpace) >= 0 ||
		strings.IndexFunc(ref, unicode.IsControl) >= 0 {
		return Repository{}, ErrInvalidInput
	}
	name := strings.TrimSuffix(m[2], ".git")
	if name == "" || name == "." || name == ".." {
		return Repository{}, ErrInvalidInput
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "" || part == "." || part == ".." {
			return Repository{}, ErrInvalidInput
		}
	}
	return Repository{Owner: m[1], Name: name, Ref: ref}, nil
}

type GitHubScanTarget struct {
	Repository
	CommitSHA CommitSHA
}

func (sha CommitSHA) Valid() bool {
	return commitSHA.MatchString(string(sha))
}

func ValidateRequest(owner OwnerID, key IdempotencyKey, credential CredentialID) error {
	for _, field := range []string{string(owner), string(key), string(credential)} {
		if strings.TrimSpace(field) == "" || strings.IndexFunc(field, unicode.IsControl) >= 0 {
			return ErrInvalidInput
		}
	}
	return nil
}

type Scan struct {
	id         ScanID
	owner      OwnerID
	name       string
	credential CredentialID
	key        IdempotencyKey
	target     GitHubScanTarget
	status     string
}

type ScanJob struct {
	id     JobID
	scanID ScanID
	status string
}

const (
	Pending   = "pending"
	GitHubJob = "github_scan"
)

func NewScan(owner OwnerID, key IdempotencyKey, credential CredentialID, name string, target GitHubScanTarget) (Scan, ScanJob, error) {
	if ValidateRequest(owner, key, credential) != nil || target.Owner == "" || target.Name == "" || target.Ref == "" {
		return Scan{}, ScanJob{}, ErrInvalidInput
	}
	if !target.CommitSHA.Valid() {
		return Scan{}, ScanJob{}, ErrInvalidCommit
	}
	if name = strings.TrimSpace(name); name == "" {
		name = target.Owner + "/" + target.Name
	}
	scan := Scan{
		id: ScanID("scan_" + rand.Text()), owner: owner, name: name, credential: credential,
		key: key, target: target, status: Pending,
	}
	job := ScanJob{id: JobID("job_" + rand.Text()), scanID: scan.id, status: "queued"}
	return scan, job, nil
}

func (s Scan) ID() ScanID                 { return s.id }
func (s Scan) OwnerID() OwnerID           { return s.owner }
func (s Scan) Name() string               { return s.name }
func (s Scan) CredentialID() CredentialID { return s.credential }
func (s Scan) Key() IdempotencyKey        { return s.key }
func (s Scan) Target() GitHubScanTarget   { return s.target }
func (s Scan) Source() string             { return "github" }
func (s Scan) Status() string             { return s.status }
func (j ScanJob) ID() JobID               { return j.id }
func (j ScanJob) ScanID() ScanID          { return j.scanID }
func (j ScanJob) Status() string          { return j.status }
func (j ScanJob) Type() string            { return GitHubJob }
