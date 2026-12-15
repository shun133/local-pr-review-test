CREATE TABLE scans (
    id text PRIMARY KEY,
    owner_id text NOT NULL,
    idempotency_key text NOT NULL,
    source text NOT NULL,
    name text NOT NULL,
    credential_id text NOT NULL,
    repository_owner text NOT NULL,
    repository_name text NOT NULL,
    ref text NOT NULL,
    commit_sha text NOT NULL CHECK (commit_sha <> ''),
    status text NOT NULL,
    UNIQUE (owner_id, idempotency_key)
);

CREATE TABLE scan_jobs (
    id text PRIMARY KEY,
    scan_id text NOT NULL REFERENCES scans (id),
    job_type text NOT NULL,
    status text NOT NULL,
    UNIQUE (scan_id, job_type)
);
