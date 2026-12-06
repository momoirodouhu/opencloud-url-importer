package worker

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/opencloud-url-importer/backend/internal/opencloud"
	"github.com/opencloud-url-importer/backend/internal/security"
	"github.com/opencloud-url-importer/backend/internal/store"
)

type queuedTask struct {
	jobID       string
	userID      string
	bearerToken string
}

// SubmitInput holds parameters for creating a new import job.
type SubmitInput struct {
	UserID        string
	BasicUsername string
	BearerToken   string
	URL           string
	SpaceID       string
	TargetPath    string
	Filename      string
}

// Manager coordinates the bounded worker pool, job persistence, App Token lifecycle,
// and SSE progress broadcasting.
type Manager struct {
	store       *store.Store
	oc          *opencloud.Client
	safeClient  *http.Client
	tokens      *TokenManager
	broker      *Broker
	tusSupport  opencloud.TUSSupport
	dataDir     string
	maxFileSize int64
	logger      *slog.Logger

	queue chan queuedTask

	mu            sync.Mutex
	activeCancels map[string]context.CancelFunc
	canceledIDs   map[string]bool

	wg sync.WaitGroup
}

// NewManager creates a Manager with maxConcurrent worker goroutines.
func NewManager(
	st *store.Store,
	oc *opencloud.Client,
	safeClient *http.Client,
	tokens *TokenManager,
	broker *Broker,
	tusSupport opencloud.TUSSupport,
	dataDir string,
	maxConcurrent int,
	maxFileSize int64,
	logger *slog.Logger,
) *Manager {
	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}
	return &Manager{
		store:         st,
		oc:            oc,
		safeClient:    safeClient,
		tokens:        tokens,
		broker:        broker,
		tusSupport:    tusSupport,
		dataDir:       dataDir,
		maxFileSize:   maxFileSize,
		logger:        logger,
		queue:         make(chan queuedTask, 256),
		activeCancels: make(map[string]context.CancelFunc),
		canceledIDs:   make(map[string]bool),
	}
}

// Start launches the worker pool goroutines and re-queues any interrupted jobs.
func (m *Manager) Start(ctx context.Context, maxConcurrent int) {
	if maxConcurrent <= 0 {
		maxConcurrent = 4
	}
	if err := os.MkdirAll(m.dataDir, 0o755); err == nil {
		if matches, globErr := filepath.Glob(filepath.Join(m.dataDir, "url-importer-spool-*")); globErr == nil {
			for _, p := range matches {
				_ = os.Remove(p)
			}
		}
	}

	for i := 0; i < maxConcurrent; i++ {
		m.wg.Add(1)
		go m.workerLoop(ctx)
	}

	if jobs, err := m.store.ListInterruptedJobs(ctx); err != nil {
		m.logger.Warn("failed to list interrupted jobs", "error", err)
	} else {
		for _, j := range jobs {
			m.enqueue(queuedTask{jobID: j.ID, userID: j.UserID})
		}
	}
}

// Wait blocks until all worker goroutines exit (after ctx is canceled).
func (m *Manager) Wait() {
	m.wg.Wait()
}

// Submit validates and persists a new job, then enqueues it for execution.
func (m *Manager) Submit(ctx context.Context, in SubmitInput) (store.Job, error) {
	parsedURL, err := security.ValidateURL(in.URL)
	if err != nil {
		return store.Job{}, err
	}
	if strings.TrimSpace(in.SpaceID) == "" {
		return store.Job{}, errors.New("spaceId is required")
	}

	filename := strings.TrimSpace(in.Filename)
	if filename == "" {
		filename = guessFilenameFromURL(parsedURL)
	} else {
		filename = path.Base(filename)
	}

	job := store.Job{
		ID:            newUUID(),
		UserID:        in.UserID,
		BasicUsername: in.BasicUsername,
		URL:           parsedURL.String(),
		SpaceID:       in.SpaceID,
		TargetPath:    in.TargetPath,
		Filename:      filename,
		Status:        store.StatusQueued,
		TotalBytes:    -1,
	}
	if err := m.store.CreateJob(ctx, job); err != nil {
		return store.Job{}, err
	}
	m.broker.Publish(job)
	m.enqueue(queuedTask{jobID: job.ID, userID: job.UserID, bearerToken: in.BearerToken})
	return job, nil
}

// Resume re-enqueues a paused_expired or failed job with a fresh OIDC Bearer token.
func (m *Manager) Resume(ctx context.Context, jobID, userID, basicUsername, bearerToken string) (store.Job, error) {
	job, err := m.store.GetJob(ctx, jobID, userID)
	if err != nil {
		return store.Job{}, err
	}
	if job.Status != store.StatusPausedExpired && job.Status != store.StatusFailed {
		return store.Job{}, fmt.Errorf("job in status %q cannot be resumed", job.Status)
	}
	if basicUsername != "" {
		job.BasicUsername = basicUsername
	}
	job.Status = store.StatusQueued
	job.ErrorMessage = ""
	if err := m.store.UpdateJob(ctx, job); err != nil {
		return store.Job{}, err
	}
	m.broker.Publish(job)
	m.enqueue(queuedTask{jobID: job.ID, userID: job.UserID, bearerToken: bearerToken})
	return job, nil
}

// CancelOrDelete cancels an active/queued job or deletes a terminal job.
func (m *Manager) CancelOrDelete(ctx context.Context, jobID, userID string) (canceled bool, err error) {
	job, err := m.store.GetJob(ctx, jobID, userID)
	if err != nil {
		return false, err
	}

	if job.Status.IsTerminal() {
		deleted, err := m.store.DeleteJob(ctx, jobID, userID)
		if err != nil {
			return false, err
		}
		if !deleted {
			return false, store.ErrJobNotFound
		}
		return false, nil
	}

	m.mu.Lock()
	m.canceledIDs[jobID] = true
	cancel := m.activeCancels[jobID]
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}

	job.Status = store.StatusCanceled
	job.ErrorMessage = "canceled by user"
	if err := m.store.UpdateJob(ctx, job); err != nil {
		return true, err
	}
	m.broker.Publish(job)
	return true, nil
}

func (m *Manager) enqueue(task queuedTask) {
	m.queue <- task
}

func (m *Manager) workerLoop(ctx context.Context) {
	defer m.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case task := <-m.queue:
			m.processTask(ctx, task)
		}
	}
}

func (m *Manager) processTask(parentCtx context.Context, task queuedTask) {
	m.mu.Lock()
	if m.canceledIDs[task.jobID] {
		delete(m.canceledIDs, task.jobID)
		m.mu.Unlock()
		return
	}
	jobCtx, cancel := context.WithCancel(parentCtx)
	m.activeCancels[task.jobID] = cancel
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.activeCancels, task.jobID)
		delete(m.canceledIDs, task.jobID)
		m.mu.Unlock()
	}()

	job, err := m.store.GetJob(jobCtx, task.jobID, task.userID)
	if err != nil || job.Status == store.StatusCanceled {
		return
	}

	appToken, err := m.tokens.Acquire(jobCtx, job.UserID, task.bearerToken)
	if err != nil {
		if errors.Is(err, opencloud.ErrUnauthorized) {
			m.markPausedExpired(job, "authentication expired; please resume")
		} else {
			m.markFailed(job, fmt.Sprintf("failed to acquire app token: %v", err))
		}
		return
	}
	defer m.tokens.Release(job.UserID)

	m.executeTransfer(jobCtx, job, appToken)
}

func (m *Manager) executeTransfer(ctx context.Context, job store.Job, appToken string) {
	var startOffset int64
	if job.TUSLocation != "" {
		offset, err := m.oc.GetTUSOffset(ctx, job.BasicUsername, appToken, job.TUSLocation)
		switch {
		case err == nil:
			startOffset = offset
			if job.TotalBytes >= 0 && startOffset >= job.TotalBytes {
				job.BytesTransferred = startOffset
				m.markCompleted(job)
				return
			}
		case errors.Is(err, opencloud.ErrNotFound):
			job.TUSLocation = ""
			startOffset = 0
		case errors.Is(err, opencloud.ErrUnauthorized):
			m.tokens.Invalidate(job.UserID)
			m.markPausedExpired(job, "OpenCloud session expired; please resume")
			return
		default:
			if ctx.Err() != nil {
				return
			}
			m.markFailed(job, fmt.Sprintf("TUS HEAD failed: %v", err))
			return
		}
	}

	srcReq, err := http.NewRequestWithContext(ctx, http.MethodGet, job.URL, nil)
	if err != nil {
		m.markFailed(job, err.Error())
		return
	}
	if startOffset > 0 {
		srcReq.Header.Set("Range", fmt.Sprintf("bytes=%d-", startOffset))
	}

	srcResp, err := m.safeClient.Do(srcReq)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		m.markFailed(job, fmt.Sprintf("fetch source failed: %v", err))
		return
	}
	defer srcResp.Body.Close()

	if srcResp.StatusCode < 200 || srcResp.StatusCode >= 300 {
		m.markFailed(job, fmt.Sprintf("source returned status %d", srcResp.StatusCode))
		return
	}

	// If source ignored Range and returned 200 OK, restart TUS from byte 0.
	if startOffset > 0 && srcResp.StatusCode == http.StatusOK {
		job.TUSLocation = ""
		startOffset = 0
	}

	if fn := resolveDispositionFilename(srcResp.Header.Get("Content-Disposition")); fn != "" {
		job.Filename = fn
	}

	totalBytes := job.TotalBytes
	if startOffset == 0 {
		totalBytes = srcResp.ContentLength
	} else if srcResp.ContentLength >= 0 && totalBytes < 0 {
		totalBytes = startOffset + srcResp.ContentLength
	}
	if m.maxFileSize > 0 && totalBytes > m.maxFileSize {
		m.markFailed(job, "source file exceeds MAX_FILE_SIZE_BYTES")
		return
	}
	job.TotalBytes = totalBytes

	var reader io.Reader = srcResp.Body
	if m.maxFileSize > 0 {
		reader = io.LimitReader(srcResp.Body, m.maxFileSize+1)
	}

	deferLength := false
	if job.TotalBytes < 0 {
		if m.tusSupport.SupportsDeferLength() {
			deferLength = true
		} else {
			tmpFile, size, err := m.spoolWithProgress(ctx, &job, reader)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				m.markFailed(job, err.Error())
				return
			}
			defer func() {
				name := tmpFile.Name()
				_ = tmpFile.Close()
				_ = os.Remove(name)
			}()
			job.TotalBytes = size
			job.BytesTransferred = 0
			reader = tmpFile
		}
	}

	if job.TUSLocation == "" {
		tusURL, err := m.oc.CreateTUSSession(
			ctx,
			job.BasicUsername,
			appToken,
			job.SpaceID,
			job.TargetPath,
			job.Filename,
			job.TotalBytes,
			deferLength,
		)
		if err != nil {
			if errors.Is(err, opencloud.ErrUnauthorized) {
				m.tokens.Invalidate(job.UserID)
				m.markPausedExpired(job, "OpenCloud session expired; please resume")
				return
			}
			if ctx.Err() != nil {
				return
			}
			m.markFailed(job, fmt.Sprintf("create TUS session failed: %v", err))
			return
		}
		job.TUSLocation = tusURL
	}

	job.Status = store.StatusUploading
	job.BytesTransferred = startOffset
	m.persistAndPublish(ctx, job)

	lastPersist := time.Now()
	uploaded, err := m.oc.StreamToTUS(
		ctx,
		job.BasicUsername,
		appToken,
		job.TUSLocation,
		startOffset,
		m.tusSupport.MaxChunkSize,
		reader,
		func(offset int64) {
			job.BytesTransferred = offset
			if time.Since(lastPersist) >= 500*time.Millisecond {
				lastPersist = time.Now()
				m.persistAndPublish(ctx, job)
			} else {
				m.broker.Publish(job)
			}
		},
	)
	if err != nil {
		if errors.Is(err, opencloud.ErrUnauthorized) {
			m.tokens.Invalidate(job.UserID)
			job.BytesTransferred = uploaded
			m.markPausedExpired(job, "OpenCloud session expired; please resume")
			return
		}
		if ctx.Err() != nil {
			return
		}
		job.BytesTransferred = uploaded
		m.markFailed(job, fmt.Sprintf("TUS stream failed: %v", err))
		return
	}

	job.BytesTransferred = uploaded
	if job.TotalBytes < 0 {
		job.TotalBytes = uploaded
	}
	m.markCompleted(job)
}

func (m *Manager) spoolWithProgress(ctx context.Context, job *store.Job, r io.Reader) (*os.File, int64, error) {
	if m.dataDir != "" {
		_ = os.MkdirAll(m.dataDir, 0o755)
	}
	f, err := os.CreateTemp(m.dataDir, "url-importer-spool-*")
	if err != nil {
		return nil, 0, fmt.Errorf("create spool file: %w", err)
	}

	job.Status = store.StatusSpooling
	job.BytesTransferred = 0
	m.persistAndPublish(ctx, *job)

	buf := make([]byte, 256*1024)
	var total int64
	lastPublish := time.Now()

	for {
		if ctx.Err() != nil {
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return nil, 0, ctx.Err()
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			if _, writeErr := f.Write(buf[:n]); writeErr != nil {
				name := f.Name()
				_ = f.Close()
				_ = os.Remove(name)
				return nil, 0, fmt.Errorf("write spool file: %w", writeErr)
			}
			total += int64(n)
			if m.maxFileSize > 0 && total > m.maxFileSize {
				name := f.Name()
				_ = f.Close()
				_ = os.Remove(name)
				return nil, 0, errors.New("source file exceeds MAX_FILE_SIZE_BYTES")
			}
			job.BytesTransferred = total
			if time.Since(lastPublish) >= 500*time.Millisecond {
				lastPublish = time.Now()
				m.persistAndPublish(ctx, *job)
			} else {
				m.broker.Publish(*job)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			name := f.Name()
			_ = f.Close()
			_ = os.Remove(name)
			return nil, 0, fmt.Errorf("read source during spool: %w", readErr)
		}
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return nil, 0, fmt.Errorf("rewind spool file: %w", err)
	}
	return f, total, nil
}

func (m *Manager) persistAndPublish(ctx context.Context, job store.Job) {
	if err := m.store.UpdateJob(ctx, job); err != nil && !errors.Is(err, context.Canceled) {
		m.logger.Warn("failed to persist job", "jobId", job.ID, "error", err)
	}
	m.broker.Publish(job)
}

func (m *Manager) markCompleted(job store.Job) {
	job.Status = store.StatusCompleted
	job.ErrorMessage = ""
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.persistAndPublish(ctx, job)
}

func (m *Manager) markPausedExpired(job store.Job, msg string) {
	job.Status = store.StatusPausedExpired
	job.ErrorMessage = msg
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.persistAndPublish(ctx, job)
}

func (m *Manager) markFailed(job store.Job, msg string) {
	job.Status = store.StatusFailed
	job.ErrorMessage = msg
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.persistAndPublish(ctx, job)
}

func resolveDispositionFilename(cd string) string {
	if cd == "" {
		return ""
	}
	_, params, err := mime.ParseMediaType(cd)
	if err != nil {
		return ""
	}
	if fn := strings.TrimSpace(params["filename"]); fn != "" {
		return path.Base(fn)
	}
	return ""
}

func guessFilenameFromURL(u *url.URL) string {
	if u != nil && u.Path != "" {
		base := path.Base(u.Path)
		if base != "" && base != "/" && base != "." {
			return base
		}
	}
	return "download"
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}
