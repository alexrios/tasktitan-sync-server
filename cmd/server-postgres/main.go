package main

import (
	"context"
	"errors"
	"os"

	"github.com/alexrios/tasktitan-sync-server/internal/cmd"
	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/storage/postgres"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	Version   = "dev"
	BuildTime = "unknown"
)

func main() {
	app := cmd.NewApp("tasktitan-sync-server-postgres",
		"A sync server for TaskChampion that provides task synchronization\nacross multiple devices using a PostgreSQL backend for storage.",
		cmd.StorageBackend{
			Name: "PostgreSQL",
			SetupFlags: func(serveCmd *cobra.Command) {
				serveCmd.Flags().String("database-url", "", "PostgreSQL connection string (required)")
				_ = viper.BindPFlag("storage.database_url", serveCmd.Flags().Lookup("database-url"))
			},
			Prepare: func(cfg *config.Config) error {
				if cfg.Storage.DatabaseURL == "" {
					return errors.New("DATABASE_URL environment variable, --database-url flag, or config file setting is required")
				}
				return nil
			},
			NewStorage: func(ctx context.Context, cfg *config.Config) (core.Storage, func(), error) {
				s, err := postgres.New(ctx, cfg.Storage.DatabaseURL, postgres.PoolConfig{
					MaxConns:        cfg.Storage.PGMaxConns,
					MinConns:        cfg.Storage.PGMinConns,
					MaxConnLifetime: cfg.Storage.PGMaxConnLifetime,
					MaxConnIdleTime: cfg.Storage.PGMaxConnIdleTime,
				})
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
