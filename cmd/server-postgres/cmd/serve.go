package cmd

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/server"
	"github.com/alexrios/tasktitan-sync-server/internal/storage/postgres"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the TaskChampion sync server with PostgreSQL backend",
	Long: `Start the TaskChampion sync server with the specified configuration.
The server will listen on the configured addresses and handle sync requests using PostgreSQL for storage.`,
	RunE: runServe,
}

func init() {
	rootCmd.AddCommand(serveCmd)

	// Server flags
	serveCmd.Flags().StringSlice("listen", []string{}, "Listen addresses (can be specified multiple times)")
	serveCmd.Flags().Bool("create-clients", true, "Enable automatic client creation")
	serveCmd.Flags().StringSlice("allow-client-id", []string{}, "Allow specific client UUIDs (can be specified multiple times)")

	// Storage flags
	serveCmd.Flags().String("database-url", "", "PostgreSQL connection string (required)")

	// Snapshot flags
	serveCmd.Flags().Int("snapshot-days", 14, "Days between snapshot requests")
	serveCmd.Flags().Int("snapshot-versions", 100, "Versions between snapshot requests")

	// Bind flags to viper
	viper.BindPFlag("server.listen_addrs", serveCmd.Flags().Lookup("listen"))
	viper.BindPFlag("server.create_clients", serveCmd.Flags().Lookup("create-clients"))
	viper.BindPFlag("server.allow_client_ids", serveCmd.Flags().Lookup("allow-client-id"))
	viper.BindPFlag("storage.database_url", serveCmd.Flags().Lookup("database-url"))
	viper.BindPFlag("snapshot.days", serveCmd.Flags().Lookup("snapshot-days"))
	viper.BindPFlag("snapshot.versions", serveCmd.Flags().Lookup("snapshot-versions"))
}

func runServe(cmd *cobra.Command, args []string) error {
	// Load configuration
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return err
	}

	// Validate database URL
	if cfg.Storage.DatabaseURL == "" {
		return errors.New("DATABASE_URL environment variable, --database-url flag, or config file setting is required")
	}

	// Setup logger
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Print startup information
	slog.Info("Starting TaskChampion Sync Server (PostgreSQL)",
		"version", Version,
		"listen", cfg.Server.ListenAddrs,
	)

	// Initialize PostgreSQL storage
	ctx := context.Background()
	storage, err := postgres.New(ctx, cfg.Storage.DatabaseURL)
	if err != nil {
		return err
	}
	defer storage.Close()

	slog.Info("PostgreSQL storage initialized")

	// Configure core server
	coreConfig := core.ServerConfig{
		SnapshotDays:     int64(cfg.Snapshot.Days),
		SnapshotVersions: uint32(cfg.Snapshot.Versions),
	}
	coreServer := core.NewServer(coreConfig, storage)

	// Configure HTTP server
	serverConfig := server.DefaultConfig()
	serverConfig.CreateClients = cfg.Server.CreateClients

	// Parse and set client allowlist if provided
	if clientAllowlist, err := cfg.ParseClientIDs(); err != nil {
		return err
	} else if clientAllowlist != nil {
		serverConfig.ClientIDAllowlist = clientAllowlist
		slog.Info("Client allowlist enabled", "count", len(serverConfig.ClientIDAllowlist))
	}

	httpServer := server.New(serverConfig, coreServer)

	// Create HTTP servers for each listen address
	servers := make([]*http.Server, len(cfg.Server.ListenAddrs))
	for i, addr := range cfg.Server.ListenAddrs {
		servers[i] = &http.Server{
			Addr:           addr,
			Handler:        httpServer,
			ReadTimeout:    time.Duration(cfg.Server.ReadTimeout) * time.Second,
			WriteTimeout:   time.Duration(cfg.Server.WriteTimeout) * time.Second,
			IdleTimeout:    time.Duration(cfg.Server.IdleTimeout) * time.Second,
			MaxHeaderBytes: cfg.Server.MaxHeaderBytes,
		}

		// Start server in goroutine
		go func(srv *http.Server) {
			slog.Info("HTTP server listening", "address", srv.Addr)
			if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("HTTP server error on %s: %v", srv.Addr, err)
			}
		}(servers[i])
	}

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	slog.Info("Shutting down gracefully...")

	// Graceful shutdown
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, srv := range servers {
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error("Server shutdown error", "error", err)
		}
	}

	slog.Info("Server stopped")
	return nil
}
