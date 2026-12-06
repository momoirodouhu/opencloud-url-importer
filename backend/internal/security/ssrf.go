package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	// ErrInvalidScheme is returned when a URL does not use http or https.
	ErrInvalidScheme = errors.New("only http and https schemes are allowed")
	// ErrBlockedAddress is returned when a target resolves to a disallowed IP range.
	ErrBlockedAddress = errors.New("target IP address is blocked by SSRF policy")
)

var extraBlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),   // CGNAT (RFC 6598)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF Protocol Assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // TEST-NET-1
	netip.MustParsePrefix("198.18.0.0/15"),   // Benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),  // TEST-NET-3
	netip.MustParsePrefix("240.0.0.0/4"),     // Reserved / Broadcast
}

// ValidateURL ensures the URL uses http/https and has a non-empty host.
func ValidateURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, ErrInvalidScheme
	}
	if u.Hostname() == "" {
		return nil, errors.New("URL host is empty")
	}
	return u, nil
}

// IsPublicAddr reports whether addr is a globally routable unicast address.
func IsPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsUnspecified() {
		return false
	}
	for _, prefix := range extraBlockedPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// IsAllowedAddr reports whether addr is permitted by allowedPrefixes or is a
// globally routable unicast address.
func IsAllowedAddr(addr netip.Addr, allowedPrefixes []netip.Prefix) bool {
	addr = addr.Unmap()
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range allowedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return IsPublicAddr(addr)
}

// NewSafeHTTPClient returns an http.Client whose connections are restricted to
// public IP addresses at socket-dial time and across redirects.
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	return NewSafeHTTPClientWithAllowlist(timeout, nil)
}

// NewSafeHTTPClientWithAllowlist returns an http.Client whose connections are
// restricted to public IP addresses or addresses matching allowedPrefixes at
// socket-dial time and across redirects.
func NewSafeHTTPClientWithAllowlist(timeout time.Duration, allowedPrefixes []netip.Prefix) *http.Client {
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("invalid remote address %q: %w", address, err)
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("invalid remote IP %q: %w", host, err)
			}
			if !IsAllowedAddr(addr, allowedPrefixes) {
				return fmt.Errorf("%w: %s", ErrBlockedAddress, addr.String())
			}
			return nil
		},
	}

	transport := &http.Transport{
		Proxy:                 nil, // Never bypass SSRF controls via environment proxies.
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}

	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if _, err := ValidateURL(req.URL.String()); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			return nil
		},
	}
}

// ResolveAndValidateHost resolves host using the given resolver (or net.DefaultResolver
// when nil) and verifies all returned IPs are public. Useful for pre-flight checks.
func ResolveAndValidateHost(ctx context.Context, resolver *net.Resolver, host string) error {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsPublicAddr(ip) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, ip.String())
		}
		return nil
	}
	addrs, err := resolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return fmt.Errorf("DNS lookup failed for %q: %w", host, err)
	}
	if len(addrs) == 0 {
		return fmt.Errorf("no IP addresses found for %q", host)
	}
	for _, addr := range addrs {
		if !IsPublicAddr(addr) {
			return fmt.Errorf("%w: %s (%s)", ErrBlockedAddress, host, addr.String())
		}
	}
	return nil
}
