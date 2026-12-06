package worker

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/opencloud-url-importer/backend/internal/opencloud"
)

type tokenEntry struct {
	tokenID string
	token   string
	bearer  string
	refs    int
}

// TokenManager shares a single OpenCloud App Token per user across concurrent jobs
// using reference counting, deleting it when the active job count reaches zero.
type TokenManager struct {
	oc     *opencloud.Client
	expiry string
	logger *slog.Logger

	mu      sync.Mutex
	entries map[string]*tokenEntry
}

// NewTokenManager creates a TokenManager.
func NewTokenManager(oc *opencloud.Client, expiry string, logger *slog.Logger) *TokenManager {
	return &TokenManager{
		oc:      oc,
		expiry:  expiry,
		logger:  logger,
		entries: make(map[string]*tokenEntry),
	}
}

// Acquire returns a valid App Token for userID, creating one if none is active,
// and increments the user's reference count.
func (m *TokenManager) Acquire(ctx context.Context, userID, bearerToken string) (string, error) {
	m.mu.Lock()
	if e, ok := m.entries[userID]; ok && e.token != "" {
		e.refs++
		if bearerToken != "" {
			e.bearer = bearerToken
		}
		tok := e.token
		m.mu.Unlock()
		return tok, nil
	}
	m.mu.Unlock()

	if bearerToken == "" {
		return "", opencloud.ErrUnauthorized
	}

	created, err := m.oc.CreateAppToken(ctx, bearerToken, m.expiry)
	if err != nil {
		return "", err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.entries[userID]; ok && e.token != "" {
		// Another goroutine raced and created one first; keep the existing one and
		// best-effort delete the duplicate.
		e.refs++
		if bearerToken != "" {
			e.bearer = bearerToken
		}
		go m.deleteAsync(bearerToken, created.ID)
		return e.token, nil
	}

	m.entries[userID] = &tokenEntry{
		tokenID: created.ID,
		token:   created.Token,
		bearer:  bearerToken,
		refs:    1,
	}
	return created.Token, nil
}

// Release decrements the reference count for userID and revokes the App Token
// when no active jobs remain.
func (m *TokenManager) Release(userID string) {
	m.mu.Lock()
	e, ok := m.entries[userID]
	if !ok {
		m.mu.Unlock()
		return
	}
	e.refs--
	if e.refs > 0 {
		m.mu.Unlock()
		return
	}
	delete(m.entries, userID)
	bearer, tokenID := e.bearer, e.tokenID
	m.mu.Unlock()

	if bearer != "" && tokenID != "" {
		m.deleteAsync(bearer, tokenID)
	}
}

// Invalidate drops any cached App Token for userID (e.g. after 401/403).
func (m *TokenManager) Invalidate(userID string) {
	m.mu.Lock()
	e, ok := m.entries[userID]
	if !ok {
		m.mu.Unlock()
		return
	}
	delete(m.entries, userID)
	bearer, tokenID := e.bearer, e.tokenID
	m.mu.Unlock()

	if bearer != "" && tokenID != "" {
		m.deleteAsync(bearer, tokenID)
	}
}

func (m *TokenManager) deleteAsync(bearer, tokenID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.oc.DeleteAppToken(ctx, bearer, tokenID); err != nil {
		m.logger.Warn("failed to revoke app token", "tokenId", tokenID, "error", err)
	}
}
