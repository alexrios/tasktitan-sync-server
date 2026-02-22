package cmd

import (
	"context"
	"log/slog"
	"os"

	"github.com/alexrios/tasktitan-sync-server/internal/cmd"
	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/storage/sqlite"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// serveCmd represents the serve command
var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the TaskChampion sync server",
	Long: `Start the TaskChampion sync server with the specified configuration.
The server will listen on the configured addresses and handle sync requests.`,
	RunE: runServe,
}

func init() {
	rootCmd.AddCommand(serveCmd)

	// Server flags
	serveCmd.Flags().StringSlice("listen", []string{}, "Listen addresses (can be specified multiple times)")
	serveCmd.Flags().Bool("create-clients", true, "Enable automatic client creation")
	serveCmd.Flags().StringSlice("allow-client-id", []string{}, "Allow specific client UUIDs (can be specified multiple times)")

	// Storage flags
	serveCmd.Flags().String("data-dir", "./data", "Data directory for SQLite database")

	// Snapshot flags
	serveCmd.Flags().Int("snapshot-days", 14, "Days between snapshot requests")
	serveCmd.Flags().Int("snapshot-versions", 100, "Versions between snapshot requests")

	// Body size flag
	serveCmd.Flags().Int("max-body-size", 104857600, "Maximum request body size in bytes")

	// Logging flags
	serveCmd.Flags().String("log-format", "text", "Log format: text or json")
	serveCmd.Flags().String("log-level", "info", "Log level: debug, info, warn, error")

	// Bind flags to viper
	viper.BindPFlag("server.listen_addrs", serveCmd.Flags().Lookup("listen"))
	viper.BindPFlag("server.create_clients", serveCmd.Flags().Lookup("create-clients"))
	viper.BindPFlag("server.allow_client_ids", serveCmd.Flags().Lookup("allow-client-id"))
	viper.BindPFlag("storage.data_dir", serveCmd.Flags().Lookup("data-dir"))
	viper.BindPFlag("snapshot.days", serveCmd.Flags().Lookup("snapshot-days"))
	viper.BindPFlag("snapshot.versions", serveCmd.Flags().Lookup("snapshot-versions"))
	viper.BindPFlag("server.max_body_size", serveCmd.Flags().Lookup("max-body-size"))
	viper.BindPFlag("logging.format", serveCmd.Flags().Lookup("log-format"))
	viper.BindPFlag("logging.level", serveCmd.Flags().Lookup("log-level"))
}

func runServe(_ *cobra.Command, _ []string) error {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return err
	}

	slog.Info("Starting TaskChampion Sync Server (SQLite)",
		"version", Version,
		"data_dir", cfg.Storage.DataDir,
	)

	if err := os.MkdirAll(cfg.Storage.DataDir, 0755); err != nil {
		return err
	}

	return cmd.RunServe(cfg, func(_ context.Context, cfg *config.Config) (core.Storage, func(), error) {
		storage, err := sqlite.New(cfg.Storage.DataDir)
		if err != nil {
			return nil, nil, err
		}
		return storage, func() { storage.Close() }, nil
	})
}
