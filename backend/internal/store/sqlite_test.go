package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestStoreCRUDAndIsolation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "jobs.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	job := Job{
		ID:            "job-1",
		UserID:        "user-a",
		BasicUsername: "alice",
		URL:           "https://example.com/a.zip",
		SpaceID:       "space-1",
		TargetPath:    "/Inbox",
		Filename:      "a.zip",
		Status:        StatusQueued,
		TotalBytes:    1024,
	}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Cross-user isolation
	if _, err := st.GetJob(ctx, "job-1", "user-b"); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("expected ErrJobNotFound for other user, got %v", err)
	}

	got, err := st.GetJob(ctx, "job-1", "user-a")
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != StatusQueued || got.TotalBytes != 1024 {
		t.Fatalf("unexpected job: %+v", got)
	}

	got.Status = StatusUploading
	got.BytesTransferred = 512
	got.TUSLocation = "http://opencloud:9200/data/tus/123"
	if err := st.UpdateJob(ctx, got); err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}

	interrupted, err := st.ListInterruptedJobs(ctx)
	if err != nil {
		t.Fatalf("ListInterruptedJobs: %v", err)
	}
	if len(interrupted) != 1 || interrupted[0].ID != "job-1" {
		t.Fatalf("expected 1 interrupted job, got %+v", interrupted)
	}

	deleted, err := st.DeleteJob(ctx, "job-1", "user-b")
	if err != nil || deleted {
		t.Fatalf("other user should not delete job: deleted=%v err=%v", deleted, err)
	}

	deleted, err = st.DeleteJob(ctx, "job-1", "user-a")
	if err != nil || !deleted {
		t.Fatalf("owner should delete job: deleted=%v err=%v", deleted, err)
	}
}
