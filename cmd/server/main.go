package main

import (
	"context"
	"fmt"
	"os"

	"github.com/alexrios/tasktitan-sync-server/internal/cmd"
	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/storage/sqlite"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	Version   = "dev"
	BuildTime = "unknown"
)

func main() {
	app := cmd.NewApp("tasktitan-sync-server",
		"A sync server for TaskChampion that provides task synchronization\nacross multiple devices using a SQLite backend for storage.",
		cmd.StorageBackend{
			Name: "SQLite",
			SetupFlags: func(serveCmd *cobra.Command) {
				serveCmd.Flags().String("data-dir", "./data", "Data directory for SQLite database")
				_ = viper.BindPFlag("storage.data_dir", serveCmd.Flags().Lookup("data-dir"))
			},
			Prepare: func(cfg *config.Config) error {
				if err := os.MkdirAll(cfg.Storage.DataDir, 0755); err != nil {
					return fmt.Errorf("failed to create data directory: %w", err)
				}
				return nil
			},
			NewStorage: func(_ context.Context, cfg *config.Config) (core.Storage, func(), error) {
				s, err := sqlite.New(cfg.Storage.DataDir)
				if err != nil {
					return nil, nil, err
				}
				return s, func() { s.Close() }, nil
			},
		},
	)
	app.Version = Version
	app.BuildTime = BuildTime

	if err := app.Execute(); err != nil {
		os.Exit(1)
	}
}
