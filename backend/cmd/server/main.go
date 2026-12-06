package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/opencloud-url-importer/backend/internal/config"
	"github.com/opencloud-url-importer/backend/internal/opencloud"
	"github.com/opencloud-url-importer/backend/internal/security"
	"github.com/opencloud-url-importer/backend/internal/store"
	"github.com/opencloud-url-importer/backend/internal/worker"
)

type server struct {
	cfg        config.Config
	oc         *opencloud.Client
	store      *store.Store
	broker     *worker.Broker
	manager    *worker.Manager
	tusSupport opencloud.TUSSupport
	logger     *slog.Logger
}

type createJobRequest struct {
	URL        string `json:"url"`
	SpaceID    string `json:"spaceId"`
	TargetPath string `json:"targetPath"`
	Filename   string `json:"filename"`
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg := config.Load()

	st, err := store.Open(filepath.Join(cfg.DataDir, "jobs.db"))
	if err != nil {
		logger.Error("failed to open sqlite store", "error", err)
		os.Exit(1)
	}
	defer st.Close()

	oc := opencloud.NewClient(cfg.OpenCloudInternalURL, cfg.HTTPTimeout)
	safeClient := security.NewSafeHTTPClientWithAllowlist(cfg.HTTPTimeout, cfg.SSRFAllowedCIDRs)

	capCtx, capCancel := context.WithTimeout(context.Background(), 10*time.Second)
	tusSupport, err := oc.GetTUSSupport(capCtx)
	capCancel()
	if err != nil {
		logger.Warn("failed to fetch OpenCloud TUS capabilities at startup", "error", err)
	} else {
		logger.Info("fetched OpenCloud TUS capabilities",
			"version", tusSupport.Version,
			"extension", tusSupport.Extension,
			"max_chunk_size", tusSupport.MaxChunkSize,
			"defer_length", tusSupport.SupportsDeferLength(),
		)
	}

	tokens := worker.NewTokenManager(oc, cfg.AppTokenExpiry, logger)
	broker := worker.NewBroker()
	mgr := worker.NewManager(
		st,
		oc,
		safeClient,
		tokens,
		broker,
		tusSupport,
		cfg.DataDir,
		cfg.MaxConcurrentJobs,
		cfg.MaxFileSizeBytes,
		logger,
	)

	workerCtx, workerCancel := context.WithCancel(context.Background())
	defer workerCancel()
	mgr.Start(workerCtx, cfg.MaxConcurrentJobs)

	s := &server{
		cfg:        cfg,
		oc:         oc,
		store:      st,
		broker:     broker,
		manager:    mgr,
		tusSupport: tusSupport,
		logger:     logger,
	}

	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           s.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("starting backend server",
			"port", cfg.Port,
			"opencloud", cfg.OpenCloudInternalURL,
			"maxConcurrentJobs", cfg.MaxConcurrentJobs,
		)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	workerCancel()
	mgr.Wait()
	logger.Info("server stopped")
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/url-importer/healthz", s.handleHealthz)
	mux.HandleFunc("POST /api/url-importer/jobs", s.handleCreateJob)
	mux.HandleFunc("GET /api/url-importer/jobs", s.handleListJobs)
	mux.HandleFunc("GET /api/url-importer/events", s.handleEvents)
	mux.HandleFunc("POST /api/url-importer/jobs/{id}/resume", s.handleResumeJob)
	mux.HandleFunc("DELETE /api/url-importer/jobs/{id}", s.handleDeleteJob)
	return mux
}

func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     "ok",
		"tusSupport": s.tusSupport,
	})
}

func (s *server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	user, bearer, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	var req createJobRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	job, err := s.manager.Submit(r.Context(), worker.SubmitInput{
		UserID:        user.ID,
		BasicUsername: user.BasicUsername(),
		BearerToken:   bearer,
		URL:           req.URL,
		SpaceID:       req.SpaceID,
		TargetPath:    req.TargetPath,
		Filename:      req.Filename,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, job)
}

func (s *server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	jobs, err := s.store.ListJobsByUser(r.Context(), user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list jobs")
		return
	}
	if jobs == nil {
		jobs = []store.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *server) handleResumeJob(w http.ResponseWriter, r *http.Request) {
	user, bearer, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	jobID := r.PathValue("id")
	job, err := s.manager.Resume(r.Context(), jobID, user.ID, user.BasicUsername(), bearer)
	if err != nil {
		if errors.Is(err, store.ErrJobNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	jobID := r.PathValue("id")
	canceled, err := s.manager.CancelOrDelete(r.Context(), jobID, user.ID)
	if err != nil {
		if errors.Is(err, store.ErrJobNotFound) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	status := "deleted"
	if canceled {
		status = "canceled"
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status})
}

func (s *server) handleEvents(w http.ResponseWriter, r *http.Request) {
	user, _, ok := s.authenticate(w, r)
	if !ok {
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.broker.Subscribe(user.ID)
	defer unsub()

	// Send initial snapshot of user's jobs so UI can sync immediately.
	if jobs, err := s.store.ListJobsByUser(r.Context(), user.ID); err == nil {
		if jobs == nil {
			jobs = []store.Job{}
		}
		if payload, err := json.Marshal(jobs); err == nil {
			_, _ = fmt.Fprintf(w, "event: snapshot\ndata: %s\n\n", payload)
			flusher.Flush()
		}
	}

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case job, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(job)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: job_updated\ndata: %s\n\n", payload)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *server) authenticate(w http.ResponseWriter, r *http.Request) (opencloud.User, string, bool) {
	bearer, ok := extractBearer(r.Header.Get("Authorization"))
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing or invalid Authorization Bearer token")
		return opencloud.User{}, "", false
	}
	user, err := s.oc.GetMe(r.Context(), bearer)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, opencloud.ErrUnauthorized) {
			status = http.StatusUnauthorized
		}
		writeError(w, status, err.Error())
		return opencloud.User{}, "", false
	}
	return user, bearer, true
}

func extractBearer(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	tok := strings.TrimSpace(parts[1])
	return tok, tok != ""
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
