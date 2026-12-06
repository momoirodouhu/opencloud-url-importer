package opencloud

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrUnauthorized indicates OpenCloud rejected the Bearer or Basic credentials.
	ErrUnauthorized = errors.New("opencloud unauthorized")
	// ErrNotFound indicates a resource or TUS upload session was not found.
	ErrNotFound = errors.New("opencloud resource not found")
)

const tusResponseHeaderTimeout = 10 * time.Minute

// Client communicates with OpenCloud's Graph, OCS, auth-app, and TUS endpoints.
type Client struct {
	baseURL    string
	httpClient *http.Client
	tusClient  *http.Client
}

// NewClient creates an OpenCloud client targeting baseURL (e.g. http://opencloud:9200).
func NewClient(baseURL string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	tusTransport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: tusResponseHeaderTimeout,
		IdleConnTimeout:       90 * time.Second,
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
		// TUS PATCH for large (>1GB) files can block on final server-side assembly
		// before returning 204; avoid the short total Timeout used for metadata calls.
		tusClient: &http.Client{
			Transport: tusTransport,
		},
	}
}

// User represents the subset of /graph/v1.0/me needed for auth and isolation.
type User struct {
	ID                       string `json:"id"`
	DisplayName              string `json:"displayName"`
	Mail                     string `json:"mail"`
	OnPremisesSamAccountName string `json:"onPremisesSamAccountName"`
	UserPrincipalName        string `json:"userPrincipalName"`
}

// BasicUsername returns the username identifier for Basic auth with App Tokens.
func (u User) BasicUsername() string {
	if u.OnPremisesSamAccountName != "" {
		return u.OnPremisesSamAccountName
	}
	if u.UserPrincipalName != "" {
		return u.UserPrincipalName
	}
	return u.ID
}

// TUSSupport describes OpenCloud's advertised TUS capabilities.
type TUSSupport struct {
	Version            string `json:"version"`
	Resumable          string `json:"resumable"`
	Extension          string `json:"extension"`
	MaxChunkSize       int64  `json:"max_chunk_size"`
	HTTPMethodOverride string `json:"http_method_override"`
}

// SupportsDeferLength reports whether creation-defer-length is advertised.
func (t TUSSupport) SupportsDeferLength() bool {
	for _, ext := range strings.Split(t.Extension, ",") {
		if strings.TrimSpace(ext) == "creation-defer-length" {
			return true
		}
	}
	return false
}

// AppToken represents an OpenCloud auth-app token created for TUS uploads.
type AppToken struct {
	ID             string `json:"id"`
	Token          string `json:"token"`
	Label          string `json:"label"`
	ExpirationDate string `json:"expiration_date"`
	CreatedDate    string `json:"created_date"`
}

// GetMe validates the OIDC Bearer token via GET /graph/v1.0/me.
func (c *Client) GetMe(ctx context.Context, bearerToken string) (User, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/graph/v1.0/me", nil)
	if err != nil {
		return User{}, err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return User{}, fmt.Errorf("GET /graph/v1.0/me failed: %w", err)
	}
	defer resp.Body.Close()

	if err := checkStatus(resp, http.StatusOK); err != nil {
		return User{}, err
	}

	var u User
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return User{}, fmt.Errorf("decode /graph/v1.0/me: %w", err)
	}
	if u.ID == "" {
		return User{}, errors.New("/graph/v1.0/me returned empty user id")
	}
	return u, nil
}

// GetTUSSupport queries /ocs/v1.php/cloud/capabilities?format=json for TUS capabilities.
func (c *Client) GetTUSSupport(ctx context.Context) (TUSSupport, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.baseURL+"/ocs/v1.php/cloud/capabilities?format=json",
		nil,
	)
	if err != nil {
		return TUSSupport{}, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return TUSSupport{}, fmt.Errorf("GET capabilities failed: %w", err)
	}
	defer resp.Body.Close()

	if err := checkStatus(resp, http.StatusOK); err != nil {
		return TUSSupport{}, err
	}

	var payload struct {
		OCS struct {
			Data struct {
				Capabilities struct {
					Files struct {
						TUSSupport TUSSupport `json:"tus_support"`
					} `json:"files"`
				} `json:"capabilities"`
			} `json:"data"`
		} `json:"ocs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return TUSSupport{}, fmt.Errorf("decode capabilities: %w", err)
	}
	return payload.OCS.Data.Capabilities.Files.TUSSupport, nil
}

// CreateAppToken issues an App Token via POST /auth-app/tokens?expiry=<expiry>&label=<label>
// and resolves its revocation UUID via GET /auth-app/tokens when needed.
func (c *Client) CreateAppToken(ctx context.Context, bearerToken, expiry string) (AppToken, error) {
	label := fmt.Sprintf("opencloud-url-importer (TUS upload %s)", shortRandomHex())
	q := url.Values{}
	if expiry != "" {
		q.Set("expiry", expiry)
	}
	q.Set("label", label)

	endpoint := c.baseURL + "/auth-app/tokens?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return AppToken{}, err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return AppToken{}, fmt.Errorf("POST /auth-app/tokens failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return AppToken{}, readAPIError(resp)
	}

	var tok AppToken
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		return AppToken{}, fmt.Errorf("decode /auth-app/tokens: %w", err)
	}
	if tok.Token == "" {
		return AppToken{}, errors.New("/auth-app/tokens returned empty token")
	}

	// OpenCloud auth-app returns the plaintext secret on POST without the revocation UUID;
	// look up the UUID from GET /auth-app/tokens by matching the unique label.
	if tok.ID == "" {
		if listed, listErr := c.ListAppTokens(ctx, bearerToken); listErr == nil {
			for _, item := range listed {
				if item.Label == label && item.Token != "" {
					tok.ID = item.Token
					break
				}
			}
		}
	}
	return tok, nil
}

// ListAppTokens returns existing App Token metadata (where Token holds the revocation UUID).
func (c *Client) ListAppTokens(ctx context.Context, bearerToken string) ([]AppToken, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/auth-app/tokens", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET /auth-app/tokens failed: %w", err)
	}
	defer resp.Body.Close()

	if err := checkStatus(resp, http.StatusOK); err != nil {
		return nil, err
	}

	var tokens []AppToken
	if err := json.NewDecoder(resp.Body).Decode(&tokens); err != nil {
		return nil, fmt.Errorf("decode GET /auth-app/tokens: %w", err)
	}
	return tokens, nil
}

// DeleteAppToken revokes an App Token via DELETE /auth-app/tokens?token=<tokenID>.
func (c *Client) DeleteAppToken(ctx context.Context, bearerToken, tokenID string) error {
	if tokenID == "" {
		return nil
	}
	endpoint := c.baseURL + "/auth-app/tokens?token=" + url.QueryEscape(tokenID)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearerToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("DELETE /auth-app/tokens failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return readAPIError(resp)
}

func shortRandomHex() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func basicAuthHeader(username, appToken string) string {
	creds := base64.StdEncoding.EncodeToString([]byte(username + ":" + appToken))
	return "Basic " + creds
}

func checkStatus(resp *http.Response, expected int) error {
	if resp.StatusCode == expected {
		return nil
	}
	return readAPIError(resp)
}

func readAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	msg := strings.TrimSpace(string(body))
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w (status %d): %s", ErrUnauthorized, resp.StatusCode, msg)
	case http.StatusNotFound:
		return fmt.Errorf("%w (status %d): %s", ErrNotFound, resp.StatusCode, msg)
	default:
		return fmt.Errorf("opencloud API error (status %d): %s", resp.StatusCode, msg)
	}
}
