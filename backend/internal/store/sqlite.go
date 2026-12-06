package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// JobStatus represents the lifecycle state of an import job.
type JobStatus string

const (
	StatusQueued        JobStatus = "queued"
	StatusSpooling      JobStatus = "spooling"
	StatusUploading     JobStatus = "uploading"
	StatusPausedExpired JobStatus = "paused_expired"
	StatusCompleted     JobStatus = "completed"
	StatusFailed        JobStatus = "failed"
	StatusCanceled      JobStatus = "canceled"
)

// IsTerminal reports whether the job has finished and will not run again automatically.
func (s JobStatus) IsTerminal() bool {
	return s == StatusCompleted || s == StatusFailed || s == StatusCanceled || s == StatusPausedExpired
}

// Job holds persisted metadata and progress for a URL import task.
type Job struct {
	ID               string    `json:"id"`
	UserID           string    `json:"userId"`
	BasicUsername    string    `json:"-"`
	URL              string    `json:"url"`
	SpaceID          string    `json:"spaceId"`
	TargetPath       string    `json:"targetPath"`
	Filename         string    `json:"filename"`
	Status           JobStatus `json:"status"`
	BytesTransferred int64     `json:"bytesTransferred"`
	TotalBytes       int64     `json:"totalBytes"`
	TUSLocation      string    `json:"tusLocation,omitempty"`
	ErrorMessage     string    `json:"errorMessage,omitempty"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// ErrJobNotFound is returned when a job does not exist or belongs to another user.
var ErrJobNotFound = errors.New("job not found")

// Store persists jobs in SQLite.
type Store struct {
	db *sql.DB
}

// Open initializes the SQLite database at dbPath and ensures the schema exists.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// SQLite handles concurrent readers well in WAL mode, but single writer avoids SQLITE_BUSY.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	schema := `
CREATE TABLE IF NOT EXISTS jobs (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	basic_username TEXT NOT NULL,
	url TEXT NOT NULL,
	space_id TEXT NOT NULL,
	target_path TEXT NOT NULL,
	filename TEXT NOT NULL,
	status TEXT NOT NULL,
	bytes_transferred INTEGER NOT NULL DEFAULT 0,
	total_bytes INTEGER NOT NULL DEFAULT -1,
	tus_location TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_user_created ON jobs(user_id, created_at DESC);
`
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// CreateJob inserts a new job record.
func (s *Store) CreateJob(ctx context.Context, j Job) error {
	now := time.Now().UTC()
	if j.CreatedAt.IsZero() {
		j.CreatedAt = now
	}
	if j.UpdatedAt.IsZero() {
		j.UpdatedAt = now
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO jobs (
			id, user_id, basic_username, url, space_id, target_path, filename,
			status, bytes_transferred, total_bytes, tus_location, error_message,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.UserID, j.BasicUsername, j.URL, j.SpaceID, j.TargetPath, j.Filename,
		string(j.Status), j.BytesTransferred, j.TotalBytes, j.TUSLocation, j.ErrorMessage,
		j.CreatedAt.UTC(), j.UpdatedAt.UTC(),
	)
	return err
}

// GetJob returns a job owned by userID.
func (s *Store) GetJob(ctx context.Context, id, userID string) (Job, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, user_id, basic_username, url, space_id, target_path, filename,
		       status, bytes_transferred, total_bytes, tus_location, error_message,
		       created_at, updated_at
		FROM jobs WHERE id = ? AND user_id = ?`, id, userID)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrJobNotFound
	}
	return j, err
}

// ListJobsByUser returns all jobs for userID ordered newest first.
func (s *Store) ListJobsByUser(ctx context.Context, userID string) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, basic_username, url, space_id, target_path, filename,
		       status, bytes_transferred, total_bytes, tus_location, error_message,
		       created_at, updated_at
		FROM jobs WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// ListInterruptedJobs returns jobs that were queued or active when the server stopped.
func (s *Store) ListInterruptedJobs(ctx context.Context) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, basic_username, url, space_id, target_path, filename,
		       status, bytes_transferred, total_bytes, tus_location, error_message,
		       created_at, updated_at
		FROM jobs
		WHERE status IN (?, ?, ?)
		ORDER BY created_at ASC`,
		string(StatusQueued), string(StatusSpooling), string(StatusUploading),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// UpdateJob persists mutable fields of a job.
func (s *Store) UpdateJob(ctx context.Context, j Job) error {
	j.UpdatedAt = time.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		UPDATE jobs SET
			basic_username = ?,
			filename = ?,
			status = ?,
			bytes_transferred = ?,
			total_bytes = ?,
			tus_location = ?,
			error_message = ?,
			updated_at = ?
		WHERE id = ? AND user_id = ?`,
		j.BasicUsername, j.Filename, string(j.Status),
		j.BytesTransferred, j.TotalBytes, j.TUSLocation, j.ErrorMessage,
		j.UpdatedAt, j.ID, j.UserID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrJobNotFound
	}
	return nil
}

// DeleteJob removes a job owned by userID.
func (s *Store) DeleteJob(ctx context.Context, id, userID string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM jobs WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanJob(s scanner) (Job, error) {
	var j Job
	var status string
	err := s.Scan(
		&j.ID, &j.UserID, &j.BasicUsername, &j.URL, &j.SpaceID, &j.TargetPath, &j.Filename,
		&status, &j.BytesTransferred, &j.TotalBytes, &j.TUSLocation, &j.ErrorMessage,
		&j.CreatedAt, &j.UpdatedAt,
	)
	j.Status = JobStatus(status)
	return j, err
}
