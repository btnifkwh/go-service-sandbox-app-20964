package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// main starts the entries service. HOST and PORT come from the
// environment so callers can bind an ephemeral loopback port with
// PORT=0 while the container image serves on 8080. The first stdout
// line always reports the bound address as "listening <addr>".
// DATABASE_URL selects the Postgres store and REDIS_URL enables the
// Redis cache; with neither set the process serves the seeded
// in memory catalog, which is the local development shape.
func main() {
	if err := run(); err != nil {
		log.Fatalf("entries service: %v", err)
	}
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()

	var store entryStore
	if cfg.DatabaseURL != "" {
		pg, err := openPGStore(ctx, cfg.DatabaseURL, cfg.ResetOnStart)
		if err != nil {
			return err
		}
		store = pg
	} else {
		store = newMemoryStore()
	}
	defer store.Close()

	var cache *cacheClient
	if cfg.RedisURL != "" {
		opened, err := openCache(ctx, cfg.RedisURL, cfg.CacheTTL)
		if err != nil {
			return err
		}
		cache = opened
		defer cache.Close()
		if cfg.ResetOnStart {
			if err := cache.FlushServiceKeys(ctx); err != nil {
				return fmt.Errorf("flush cache keys: %w", err)
			}
		}
	}

	application := newApp(cfg, store, cache)
	application.logf("starting %s version=%s %s",
		cfg.ServiceName, cfg.Version, cfg.backendSummary())

	listener, err := net.Listen("tcp", cfg.listenAddress())
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.listenAddress(), err)
	}
	fmt.Printf("listening %s\n", listener.Addr().String())

	server := &http.Server{
		Handler:           application.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-shutdown
		graceCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
		defer cancel()
		_ = server.Shutdown(graceCtx)
	}()

	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
