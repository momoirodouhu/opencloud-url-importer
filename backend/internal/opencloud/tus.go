package opencloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const defaultChunkSize int64 = 10 * 1000 * 1000 // 10 MB (matches OpenCloud default max_chunk_size)

// CreateTUSSession creates a TUS upload session in the target space/folder and returns
// the rewritten internal TUS upload URL.
func (c *Client) CreateTUSSession(
	ctx context.Context,
	basicUser, appToken string,
	spaceID, targetPath, filename string,
	uploadLength int64,
	deferLength bool,
) (string, error) {
	if spaceID == "" {
		return "", errors.New("spaceID is required")
	}
	if filename == "" {
		return "", errors.New("filename is required")
	}

	endpoint := buildSpaceEndpoint(c.baseURL, spaceID, targetPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("Authorization", basicAuthHeader(basicUser, appToken))
	req.Header.Set("Tus-Resumable", "1.0.0")
	if deferLength {
		req.Header.Set("Upload-Defer-Length", "1")
	} else {
		req.Header.Set("Upload-Length", strconv.FormatInt(uploadLength, 10))
	}
	encodedName := base64.StdEncoding.EncodeToString([]byte(filename))
	req.Header.Set("Upload-Metadata", "filename "+encodedName)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("TUS POST failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", readAPIError(resp)
	}

	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", errors.New("TUS POST response missing Location header")
	}
	return rewriteTUSLocation(c.baseURL, loc)
}

// GetTUSOffset queries the current uploaded byte offset via TUS HEAD.
func (c *Client) GetTUSOffset(ctx context.Context, basicUser, appToken, tusURL string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, tusURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", basicAuthHeader(basicUser, appToken))
	req.Header.Set("Tus-Resumable", "1.0.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("TUS HEAD failed: %w", err)
	}
	defer resp.Body.Close()

	if err := checkStatus(resp, http.StatusOK); err != nil {
		if resp.StatusCode == http.StatusNoContent {
			// Some servers return 204 for HEAD-equivalent checks.
		} else {
			return 0, err
		}
	}

	offsetStr := resp.Header.Get("Upload-Offset")
	if offsetStr == "" {
		return 0, errors.New("TUS HEAD response missing Upload-Offset header")
	}
	offset, err := strconv.ParseInt(offsetStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid Upload-Offset %q: %w", offsetStr, err)
	}
	return offset, nil
}

// UploadTUSChunk sends a single PATCH chunk starting at offset.
func (c *Client) UploadTUSChunk(
	ctx context.Context,
	basicUser, appToken, tusURL string,
	offset int64,
	chunk []byte,
) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, tusURL, bytes.NewReader(chunk))
	if err != nil {
		return offset, err
	}
	req.ContentLength = int64(len(chunk))
	req.Header.Set("Authorization", basicAuthHeader(basicUser, appToken))
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Offset", strconv.FormatInt(offset, 10))
	req.Header.Set("Content-Type", "application/offset+octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return offset, fmt.Errorf("TUS PATCH failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return offset, readAPIError(resp)
	}

	if nextStr := resp.Header.Get("Upload-Offset"); nextStr != "" {
		if next, err := strconv.ParseInt(nextStr, 10, 64); err == nil {
			return next, nil
		}
	}
	return offset + int64(len(chunk)), nil
}

// StreamToTUS reads from r in chunks up to chunkSize and uploads them via TUS PATCH.
// If chunkSize <= 0, defaultChunkSize (10 MB) is used.
func (c *Client) StreamToTUS(
	ctx context.Context,
	basicUser, appToken, tusURL string,
	startOffset int64,
	chunkSize int64,
	r io.Reader,
	onProgress func(uploaded int64),
) (int64, error) {
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}
	// Cap single-buffer allocation to 10 MB if a huge chunkSize is advertised.
	if chunkSize > defaultChunkSize {
		chunkSize = defaultChunkSize
	}

	buf := make([]byte, chunkSize)
	offset := startOffset

	for {
		n, readErr := io.ReadFull(r, buf)
		if n > 0 {
			nextOffset, err := c.UploadTUSChunk(ctx, basicUser, appToken, tusURL, offset, buf[:n])
			if err != nil {
				return offset, err
			}
			offset = nextOffset
			if onProgress != nil {
				onProgress(offset)
			}
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			return offset, nil
		}
		if readErr != nil {
			return offset, fmt.Errorf("read source stream: %w", readErr)
		}
	}
}

func buildSpaceEndpoint(baseURL, spaceID, targetPath string) string {
	var b strings.Builder
	b.WriteString(baseURL)
	b.WriteString("/dav/spaces/")
	b.WriteString(url.PathEscape(spaceID))

	cleaned := strings.Trim(targetPath, "/")
	if cleaned != "" {
		for _, seg := range strings.Split(cleaned, "/") {
			if seg == "" || seg == "." {
				continue
			}
			b.WriteByte('/')
			b.WriteString(url.PathEscape(seg))
		}
	}
	return b.String()
}

func rewriteTUSLocation(baseURL, location string) (string, error) {
	locURL, err := url.Parse(strings.TrimSpace(location))
	if err != nil {
		return "", fmt.Errorf("invalid TUS Location %q: %w", location, err)
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid baseURL %q: %w", baseURL, err)
	}

	path := locURL.EscapedPath()
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	rewritten := strings.TrimRight(base.String(), "/") + path
	if locURL.RawQuery != "" {
		rewritten += "?" + locURL.RawQuery
	}
	return rewritten, nil
}
