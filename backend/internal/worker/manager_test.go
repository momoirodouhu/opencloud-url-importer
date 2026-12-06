package worker

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/opencloud-url-importer/backend/internal/opencloud"
	"github.com/opencloud-url-importer/backend/internal/store"
)

func TestTokenManagerRefCount(t *testing.T) {
	var created, deleted atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth-app/tokens":
			created.Add(1)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"tok-1","token":"secret-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/auth-app/tokens":
			deleted.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	oc := opencloud.NewClient(srv.URL, 5*time.Second)
	tm := NewTokenManager(oc, "24h", slog.New(slog.NewTextHandler(io.Discard, nil)))

	tok1, err := tm.Acquire(context.Background(), "user-1", "oidc-1")
	if err != nil || tok1 != "secret-1" {
		t.Fatalf("first Acquire failed: tok=%q err=%v", tok1, err)
	}
	tok2, err := tm.Acquire(context.Background(), "user-1", "oidc-2")
	if err != nil || tok2 != "secret-1" {
		t.Fatalf("second Acquire failed: tok=%q err=%v", tok2, err)
	}
	if created.Load() != 1 {
		t.Fatalf("expected 1 CreateAppToken call, got %d", created.Load())
	}

	tm.Release("user-1")
	time.Sleep(50 * time.Millisecond)
	if deleted.Load() != 0 {
		t.Fatalf("expected 0 DeleteAppToken calls while ref=1, got %d", deleted.Load())
	}

	tm.Release("user-1")
	time.Sleep(100 * time.Millisecond)
	if deleted.Load() != 1 {
		t.Fatalf("expected 1 DeleteAppToken call when ref=0, got %d", deleted.Load())
	}
}

func TestManagerSubmitAndComplete(t *testing.T) {
	var uploaded []byte
	srcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "11")
		_, _ = w.Write([]byte("hello world"))
	}))
	defer srcSrv.Close()

	ocSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth-app/tokens":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"tok-1","token":"app-secret"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/auth-app/tokens":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/dav/spaces/"):
			w.Header().Set("Location", "/data/tus/up-1")
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPatch && r.URL.Path == "/data/tus/up-1":
			b, _ := io.ReadAll(r.Body)
			uploaded = append(uploaded, b...)
			w.Header().Set("Upload-Offset", "11")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ocSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	oc := opencloud.NewClient(ocSrv.URL, 5*time.Second)
	tm := NewTokenManager(oc, "24h", logger)
	broker := NewBroker()

	// Use srcSrv.Client() in unit test since httptest binds to 127.0.0.1.
	mgr := NewManager(st, oc, srcSrv.Client(), tm, broker, opencloud.TUSSupport{MaxChunkSize: 1024}, t.TempDir(), 2, 0, logger)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr.Start(ctx, 2)

	events, unsub := broker.Subscribe("user-1")
	defer unsub()

	job, err := mgr.Submit(ctx, SubmitInput{
		UserID:        "user-1",
		BasicUsername: "alice",
		BearerToken:   "oidc-token",
		URL:           srcSrv.URL + "/file.txt",
		SpaceID:       "space-1",
		TargetPath:    "/Inbox",
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case ev := <-events:
			if ev.ID == job.ID && ev.Status == store.StatusCompleted {
				if string(uploaded) != "hello world" {
					t.Fatalf("uploaded = %q, want %q", string(uploaded), "hello world")
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for job completion")
		}
	}
}
