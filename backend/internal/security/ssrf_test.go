package security

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestValidateURL(t *testing.T) {
	cases := []struct {
		url     string
		wantErr bool
	}{
		{"https://example.com/file.zip", false},
		{"http://example.com:8080/a", false},
		{"ftp://example.com/file.zip", true},
		{"file:///etc/passwd", true},
		{"https:///nohost", true},
	}
	for _, tc := range cases {
		_, err := ValidateURL(tc.url)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ValidateURL(%q) err=%v, wantErr=%v", tc.url, err, tc.wantErr)
		}
	}
}

func TestIsPublicAddr(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"10.0.0.1", false},
		{"172.16.0.1", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"0.0.0.0", false},
		{"::1", false},
		{"fe80::1", false},
		{"fc00::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:169.254.169.254", false},
	}
	for _, tc := range cases {
		addr := netip.MustParseAddr(tc.ip)
		if got := IsPublicAddr(addr); got != tc.want {
			t.Errorf("IsPublicAddr(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestSafeHTTPClientBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewSafeHTTPClient(5 * time.Second)
	_, err := client.Get(srv.URL)
	if err == nil {
		t.Fatal("expected SSRF client to block loopback test server, got nil error")
	}
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("expected ErrBlockedAddress, got %v", err)
	}
}

func TestIsAllowedAddr(t *testing.T) {
	allowed := []netip.Prefix{
		netip.MustParsePrefix("10.200.0.10/32"),
		netip.MustParsePrefix("10.43.13.107/32"),
	}
	cases := []struct {
		ip   string
		want bool
	}{
		{"10.200.0.10", true},
		{"10.43.13.107", true},
		{"10.200.0.11", false},
		{"192.168.1.1", false},
		{"127.0.0.1", false},
		{"8.8.8.8", true},
	}
	for _, tc := range cases {
		addr := netip.MustParseAddr(tc.ip)
		if got := IsAllowedAddr(addr, allowed); got != tc.want {
			t.Errorf("IsAllowedAddr(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestSafeHTTPClientAllowlist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	allowed := []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
	client := NewSafeHTTPClientWithAllowlist(5*time.Second, allowed)
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected allowlisted loopback request to succeed, got %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
}
