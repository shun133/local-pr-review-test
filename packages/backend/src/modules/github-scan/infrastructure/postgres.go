package infrastructure

import (
	"context"
	"database/sql"
	"errors"

	"local-pr-review-test/packages/backend/src/modules/github-scan/application"
	"local-pr-review-test/packages/backend/src/modules/github-scan/domain"
)

type Postgres struct {
	DB *sql.DB
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (p Postgres) Find(ctx context.Context, owner domain.OwnerID, key domain.IdempotencyKey) (application.StoredScan, bool, error) {
	return find(ctx, p.DB, owner, key)
}

func find(ctx context.Context, q rowQuerier, owner domain.OwnerID, key domain.IdempotencyKey) (application.StoredScan, bool, error) {
	// Replay the original creation response even if a worker has since advanced the scan.
	stored := application.StoredScan{Result: application.Result{Status: domain.Pending}}
	err := q.QueryRowContext(ctx, `
		SELECT s.id, j.id, s.commit_sha, s.repository_owner, s.repository_name, s.ref FROM scans s
		JOIN scan_jobs j ON j.scan_id = s.id AND j.job_type = $3
		WHERE s.owner_id = $1 AND s.idempotency_key = $2`,
		owner, key, domain.GitHubJob).Scan(
		&stored.Result.ScanID, &stored.Result.ScanJobID, &stored.Result.CommitSHA,
		&stored.Repository.Owner, &stored.Repository.Name, &stored.Repository.Ref,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return application.StoredScan{}, false, nil
	}
	if err != nil {
		return application.StoredScan{}, false, application.ErrPersistence
	}
	return stored, true, nil
}

func (p Postgres) SaveOrGet(ctx context.Context, scan domain.Scan, job domain.ScanJob) (application.Result, error) {
	if scan.ID() == "" || job.ID() == "" || job.ScanID() != scan.ID() {
		return application.Result{}, application.ErrPersistence
	}
	tx, err := p.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return application.Result{}, application.ErrPersistence
	}
	defer tx.Rollback()

	target := scan.Target()
	var id domain.ScanID
	err = tx.QueryRowContext(ctx, `
		INSERT INTO scans (id, owner_id, idempotency_key, source, name, credential_id,
			repository_owner, repository_name, ref, commit_sha, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (owner_id, idempotency_key) DO NOTHING RETURNING id`,
		scan.ID(), scan.OwnerID(), scan.Key(), scan.Source(), scan.Name(), scan.CredentialID(),
		target.Owner, target.Name, target.Ref, target.CommitSHA, scan.Status()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		// A separate READ COMMITTED statement sees the winner after a concurrent insert.
		stored, found, err := find(ctx, tx, scan.OwnerID(), scan.Key())
		if err != nil || !found {
			return application.Result{}, application.ErrPersistence
		}
		return stored.Replay(target.Repository)
	}
	if err != nil {
		return application.Result{}, application.ErrPersistence
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO scan_jobs (id, scan_id, job_type, status) VALUES ($1,$2,$3,$4)`,
		job.ID(), job.ScanID(), job.Type(), job.Status())
	if err != nil {
		return application.Result{}, application.ErrPersistence
	}
	if err := tx.Commit(); err != nil {
		return application.Result{}, application.ErrPersistence
	}
	return application.Result{ScanID: id, ScanJobID: job.ID(), Status: scan.Status(), CommitSHA: target.CommitSHA}, nil
}
