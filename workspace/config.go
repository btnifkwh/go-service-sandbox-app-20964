package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// config carries every runtime setting the process reads from its
// environment. Values are parsed once at startup so handlers never
// consult the environment directly and a misconfigured deployment
// fails before the listener opens.
type config struct {
	Host          string
	Port          string
	DatabaseURL   string
	RedisURL      string
	ResetOnStart  bool
	CacheTTL      time.Duration
	ReadTimeout   time.Duration
	WriteTimeout  time.Duration
	IdleTimeout   time.Duration
	ShutdownGrace time.Duration
	MaxBodyBytes  int64
	ServiceName   string
	Version       string
}

// loadConfig reads HOST, PORT, DATABASE_URL, REDIS_URL and the
// optional tuning variables, applying the defaults the container
// packaging relies on. PORT=0 asks the kernel for an ephemeral port.
func loadConfig() (config, error) {
	cfg := config{
		Host:          envOr("HOST", "0.0.0.0"),
		Port:          envOr("PORT", "8080"),
		DatabaseURL:   strings.TrimSpace(os.Getenv("DATABASE_URL")),
		RedisURL:      strings.TrimSpace(os.Getenv("REDIS_URL")),
		ResetOnStart:  envBool("RESET_ON_START"),
		CacheTTL:      90 * time.Second,
		ReadTimeout:   10 * time.Second,
		WriteTimeout:  15 * time.Second,
		IdleTimeout:   60 * time.Second,
		ShutdownGrace: 8 * time.Second,
		MaxBodyBytes:  64 << 10,
		ServiceName:   envOr("SERVICE_NAME", "entries"),
		Version:       envOr("SERVICE_VERSION", "3.0.0"),
	}
	port, err := strconv.Atoi(cfg.Port)
	if err != nil || port < 0 || port > 65535 {
		return cfg, fmt.Errorf("PORT %q is not a valid port number", cfg.Port)
	}
	if raw := os.Getenv("CACHE_TTL_SECONDS"); raw != "" {
		seconds, err := strconv.Atoi(raw)
		if err != nil || seconds < 0 || seconds > 86400 {
			return cfg, fmt.Errorf("CACHE_TTL_SECONDS %q is out of range", raw)
		}
		cfg.CacheTTL = time.Duration(seconds) * time.Second
	}
	if raw := os.Getenv("MAX_BODY_BYTES"); raw != "" {
		size, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || size < 1024 || size > 4<<20 {
			return cfg, fmt.Errorf("MAX_BODY_BYTES %q is out of range", raw)
		}
		cfg.MaxBodyBytes = size
	}
	if cfg.DatabaseURL != "" && !strings.HasPrefix(cfg.DatabaseURL, "postgres://") &&
		!strings.HasPrefix(cfg.DatabaseURL, "postgresql://") {
		return cfg, fmt.Errorf("DATABASE_URL must be a postgres connection string")
	}
	if cfg.RedisURL != "" && !strings.HasPrefix(cfg.RedisURL, "redis://") &&
		!strings.HasPrefix(cfg.RedisURL, "rediss://") {
		return cfg, fmt.Errorf("REDIS_URL must be a redis connection string")
	}
	return cfg, nil
}

func envOr(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// backendSummary names the storage and cache backends in use without
// ever printing a connection string, so startup logs stay safe to
// share with operators and support.
func (c config) backendSummary() string {
	store := "memory"
	if c.DatabaseURL != "" {
		store = "postgres"
	}
	cache := "none"
	if c.RedisURL != "" {
		cache = "redis"
	}
	return fmt.Sprintf("store=%s cache=%s reset_on_start=%v cache_ttl=%s",
		store, cache, c.ResetOnStart, c.CacheTTL)
}

// listenAddress joins host and port the way net.Listen expects,
// including bracketed IPv6 literals supplied through HOST.
func (c config) listenAddress() string {
	host := c.Host
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return host + ":" + c.Port
}
