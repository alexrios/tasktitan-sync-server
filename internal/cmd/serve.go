package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/server"
)

// StorageFactory creates a storage backend from configuration.
// The returned cleanup function is called on shutdown.
type StorageFactory func(ctx context.Context, cfg *config.Config) (core.Storage, func(), error)

// RunServe contains the shared serve logic for both SQLite and PostgreSQL binaries.
func RunServe(cfg *config.Config, storageFactory StorageFactory) error {
	// Setup logger
	opts := &slog.HandlerOptions{Level: cfg.Logging.SlogLevel()}
	var handler slog.Handler
	if cfg.Logging.Format == "json" {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))

	// Create storage
	ctx := context.Background()
	storage, cleanup, err := storageFactory(ctx, cfg)
	if err != nil {
		return err
	}
	defer cleanup()

	// Configure core server
	coreConfig := core.ServerConfig{
		SnapshotDays:     int64(cfg.Snapshot.Days),
		SnapshotVersions: uint32(cfg.Snapshot.Versions),
	}
	coreServer := core.NewServer(coreConfig, storage)

	// Configure HTTP server
	serverConfig := server.DefaultConfig()
	serverConfig.CreateClients = cfg.Server.CreateClients
	serverConfig.MaxBodySize = cfg.Server.MaxBodySize
	serverConfig.RequestTimeout = time.Duration(cfg.Server.RequestTimeout) * time.Second
	serverConfig.BatchDefaultLimit = cfg.Server.BatchDefaultLimit
	serverConfig.BatchMaxLimit = cfg.Server.BatchMaxLimit

	if clientAllowlist, err := cfg.ParseClientIDs(); err != nil {
		return err
	} else if clientAllowlist != nil {
		serverConfig.ClientIDAllowlist = clientAllowlist
		slog.Info("Client allowlist enabled", "count", len(serverConfig.ClientIDAllowlist))
	}

	httpServer := server.New(serverConfig, coreServer, server.WithStorage(storage))

	// Create and start HTTP servers
	httpServers := make([]*http.Server, len(cfg.Server.ListenAddrs))
	errCh := make(chan error, len(cfg.Server.ListenAddrs))

	for i, addr := range cfg.Server.ListenAddrs {
		httpServers[i] = &http.Server{
			Addr:           addr,
			Handler:        httpServer,
			ReadTimeout:    time.Duration(cfg.Server.ReadTimeout) * time.Second,
			WriteTimeout:   time.Duration(cfg.Server.WriteTimeout) * time.Second,
			IdleTimeout:    time.Duration(cfg.Server.IdleTimeout) * time.Second,
			MaxHeaderBytes: cfg.Server.MaxHeaderBytes,
		}

		go func(srv *http.Server) {
			slog.Info("HTTP server listening", "address", srv.Addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("HTTP server error on %s: %w", srv.Addr, err)
			}
		}(httpServers[i])
	}

	// Wait for interrupt or server error
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	select {
	case sig := <-sigChan:
		slog.Info("Received signal, shutting down", "signal", sig)
	case err := <-errCh:
		slog.Error("Server error, shutting down", "error", err)
	}

	// Graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.Server.ShutdownTimeout)*time.Second)
	defer cancel()

	for _, srv := range httpServers {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("Server shutdown error", "error", err)
		}
	}

	slog.Info("Server stopped")
	return nil
}
