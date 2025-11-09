package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/alexrios/taskchampion-sync-server/internal/core"
	"github.com/alexrios/taskchampion-sync-server/internal/server"
	"github.com/alexrios/taskchampion-sync-server/internal/storage/sqlite"
	"github.com/google/uuid"
)

// Version information
var (
	Version   = "dev"
	BuildTime = "unknown"
	GitCommit = "unknown"
)

type arrayFlags []string

func (i *arrayFlags) String() string {
	return strings.Join(*i, ",")
}

func (i *arrayFlags) Set(value string) error {
	*i = append(*i, value)
	return nil
}

func main() {
	// Command-line flags
	var (
		listenAddrs       arrayFlags
		dataDir           string
		allowClientIDs    arrayFlags
		noCreateClients   bool
		snapshotDays      int
		snapshotVersions  int
		showVersion       bool
	)

	flag.Var(&listenAddrs, "listen", "Listen address (can be specified multiple times)")
	flag.StringVar(&dataDir, "data-dir", getEnv("DATA_DIR", "./data"), "Data directory for SQLite database")
	flag.Var(&allowClientIDs, "allow-client-id", "Allow specific client UUID (can be specified multiple times)")
	flag.BoolVar(&noCreateClients, "no-create-clients", getEnvBool("CREATE_CLIENTS", false), "Disable automatic client creation")
	flag.IntVar(&snapshotDays, "snapshot-days", getEnvInt("SNAPSHOT_DAYS", 14), "Days between snapshot requests")
	flag.IntVar(&snapshotVersions, "snapshot-versions", getEnvInt("SNAPSHOT_VERSIONS", 100), "Versions between snapshot requests")
	flag.BoolVar(&showVersion, "version", false, "Show version information")

	flag.Parse()

	// Show version and exit
	if showVersion {
		fmt.Printf("TaskChampion Sync Server (SQLite)\n")
		fmt.Printf("Version:    %s\n", Version)
		fmt.Printf("Build Time: %s\n", BuildTime)
		fmt.Printf("Git Commit: %s\n", GitCommit)
		os.Exit(0)
	}

	// Parse listen addresses from environment if not set via flags
	if len(listenAddrs) == 0 {
		if envListen := os.Getenv("LISTEN"); envListen != "" {
			listenAddrs = strings.Split(envListen, ",")
		} else {
			listenAddrs = []string{"127.0.0.1:8080"}
		}
	}

	// Parse client IDs from environment if not set via flags
	if len(allowClientIDs) == 0 {
		if envClientIDs := os.Getenv("CLIENT_ID"); envClientIDs != "" {
			allowClientIDs = strings.Split(envClientIDs, ",")
		}
	}

	// Setup logger
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Print startup information
	slog.Info("Starting TaskChampion Sync Server (SQLite)",
		"version", Version,
		"data_dir", dataDir,
		"listen", listenAddrs,
	)

	// Create data directory if it doesn't exist
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		log.Fatalf("Failed to create data directory: %v", err)
	}

	// Initialize SQLite storage
	storage, err := sqlite.New(dataDir)
	if err != nil {
		log.Fatalf("Failed to initialize SQLite storage: %v", err)
	}

	slog.Info("SQLite storage initialized", "path", dataDir)

	// Configure core server
	coreConfig := core.ServerConfig{
		SnapshotDays:     int64(snapshotDays),
		SnapshotVersions: uint32(snapshotVersions),
	}
	coreServer := core.NewServer(coreConfig, storage)

	// Configure HTTP server
	serverConfig := server.DefaultConfig()
	serverConfig.CreateClients = !noCreateClients

	// Parse and set client allowlist if provided
	if len(allowClientIDs) > 0 {
		serverConfig.ClientIDAllowlist = make(map[uuid.UUID]bool)
		for _, idStr := range allowClientIDs {
			id, err := uuid.Parse(idStr)
			if err != nil {
				log.Fatalf("Invalid client UUID: %s: %v", idStr, err)
			}
			serverConfig.ClientIDAllowlist[id] = true
		}
		slog.Info("Client allowlist enabled", "count", len(serverConfig.ClientIDAllowlist))
	}

	httpServer := server.New(serverConfig, coreServer)

	// Create HTTP servers for each listen address
	servers := make([]*http.Server, len(listenAddrs))
	for i, addr := range listenAddrs {
		servers[i] = &http.Server{
			Addr:           addr,
			Handler:        httpServer,
			ReadTimeout:    10 * time.Second,
			WriteTimeout:   10 * time.Second,
			IdleTimeout:    120 * time.Second,
			MaxHeaderBytes: 1 << 20, // 1MB
		}

		// Start server in goroutine
		go func(srv *http.Server) {
			slog.Info("HTTP server listening", "address", srv.Addr)
			if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil {
			slog.Error("Server shutdown error", "error", err)
		}
	}

	slog.Info("Server stopped")
}

// getEnv returns the value of an environment variable or a default value
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// getEnvInt returns the value of an environment variable as an integer or a default value
func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		var result int
		if _, err := fmt.Sscanf(value, "%d", &result); err == nil {
			return result
		}
	}
	return defaultValue
}

// getEnvBool returns the value of an environment variable as a boolean or a default value
func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		return value == "true" || value == "1" || value == "yes"
	}
	return defaultValue
}
