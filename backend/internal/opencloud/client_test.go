package opencloud

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRewriteTUSLocation(t *testing.T) {
	got, err := rewriteTUSLocation("http://opencloud:9200", "https://cloud.kranz.momoiro.me/data/tus/abc-123?foo=1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "http://opencloud:9200/data/tus/abc-123?foo=1"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBuildSpaceEndpoint(t *testing.T) {
	got := buildSpaceEndpoint("http://opencloud:9200", "space$1", "/My Folder/Sub/")
	want := "http://opencloud:9200/dav/spaces/space$1/My%20Folder/Sub"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStreamToTUS(t *testing.T) {
	var received []byte
	var gotMetadata string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/dav/spaces/"):
			gotMetadata = r.Header.Get("Upload-Metadata")
			w.Header().Set("Location", "https://external.example.com/data/tus/upload-1")
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPatch && r.URL.Path == "/data/tus/upload-1":
			body, _ := io.ReadAll(r.Body)
			received = append(received, body...)
			w.Header().Set("Upload-Offset", "11")
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, 5*time.Second)
	ctx := context.Background()

	tusURL, err := client.CreateTUSSession(ctx, "alice", "app-tok", "space-1", "/Inbox", "hello.txt", 11, false)
	if err != nil {
		t.Fatalf("CreateTUSSession: %v", err)
	}
	if tusURL != srv.URL+"/data/tus/upload-1" {
		t.Fatalf("unexpected rewritten tusURL: %q", tusURL)
	}
	wantMeta := "filename " + base64.StdEncoding.EncodeToString([]byte("hello.txt"))
	if gotMetadata != wantMeta {
		t.Fatalf("Upload-Metadata = %q, want %q", gotMetadata, wantMeta)
	}

	uploaded, err := client.StreamToTUS(ctx, "alice", "app-tok", tusURL, 0, 5, strings.NewReader("hello world"), nil)
	if err != nil {
		t.Fatalf("StreamToTUS: %v", err)
	}
	if uploaded != 11 {
		t.Fatalf("uploaded = %d, want 11", uploaded)
	}
	if string(received) != "hello world" {
		t.Fatalf("received = %q, want %q", string(received), "hello world")
	}
}

func TestAppTokenCreateListDelete(t *testing.T) {
	var createdLabel string
	var deletedToken string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/auth-app/tokens":
			createdLabel = r.URL.Query().Get("label")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"token":"plaintext-secret","label":"` + createdLabel + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/auth-app/tokens":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[{"token":"uuid-1234","label":"` + createdLabel + `"}]`))
		case r.Method == http.MethodDelete && r.URL.Path == "/auth-app/tokens":
			deletedToken = r.URL.Query().Get("token")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := NewClient(srv.URL, 5*time.Second)
	tok, err := client.CreateAppToken(context.Background(), "oidc-jwt", "24h")
	if err != nil {
		t.Fatalf("CreateAppToken: %v", err)
	}
	if !strings.HasPrefix(createdLabel, "opencloud-url-importer (TUS upload") {
		t.Fatalf("unexpected label %q", createdLabel)
	}
	if tok.Token != "plaintext-secret" || tok.ID != "uuid-1234" {
		t.Fatalf("unexpected token struct: %+v", tok)
	}
	if err := client.DeleteAppToken(context.Background(), "oidc-jwt", tok.ID); err != nil {
		t.Fatalf("DeleteAppToken: %v", err)
	}
	if deletedToken != "uuid-1234" {
		t.Fatalf("deletedToken = %q, want uuid-1234", deletedToken)
	}
}
