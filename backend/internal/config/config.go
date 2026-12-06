package config

import (
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port                 string
	OpenCloudInternalURL string
	DataDir              string
	MaxConcurrentJobs    int
	AppTokenExpiry       string
	MaxFileSizeBytes     int64
	HTTPTimeout          time.Duration
	SSRFAllowedCIDRs     []netip.Prefix
}

// Load reads configuration from environment variables with defaults.
func Load() Config {
	return Config{
		Port:                 getEnv("PORT", "8080"),
		OpenCloudInternalURL: strings.TrimRight(getEnv("OPENCLOUD_INTERNAL_URL", "http://opencloud:9200"), "/"),
		DataDir:              getEnv("DATA_DIR", "./data"),
		MaxConcurrentJobs:    getEnvInt("MAX_CONCURRENT_JOBS", 4),
		AppTokenExpiry:       getEnv("APP_TOKEN_EXPIRY", "24h"),
		MaxFileSizeBytes:     getEnvInt64("MAX_FILE_SIZE_BYTES", 0),
		HTTPTimeout:          time.Duration(getEnvInt("HTTP_TIMEOUT_SECONDS", 30)) * time.Second,
		SSRFAllowedCIDRs:     parseCIDRs(getEnv("SSRF_ALLOWED_CIDRS", "")),
	}
}

func parseCIDRs(raw string) []netip.Prefix {
	if raw == "" {
		return nil
	}
	var prefixes []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		if p, err := netip.ParsePrefix(token); err == nil {
			prefixes = append(prefixes, p.Masked())
			continue
		}
		if addr, err := netip.ParseAddr(token); err == nil {
			addr = addr.Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return prefixes
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}
