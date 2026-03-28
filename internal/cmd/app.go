package cmd

import (
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/alexrios/tasktitan-sync-server/internal/config"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// StorageBackend defines the storage-specific parts of a binary variant.
type StorageBackend struct {
	// Name is the display name (e.g. "SQLite", "PostgreSQL").
	Name string
	// SetupFlags registers storage-specific CLI flags on the serve command.
	SetupFlags func(serveCmd *cobra.Command)
	// Prepare validates/prepares storage before starting (e.g. mkdir, check URL).
	// May be nil if no preparation is needed.
	Prepare func(cfg *config.Config) error
	// NewStorage creates the storage backend from config.
	NewStorage StorageFactory
}

// App is the CLI application, built from a StorageBackend.
type App struct {
	Version   string
	BuildTime string
	GitCommit string

	root    *cobra.Command
	cfgFile string
	backend StorageBackend
}

// NewApp builds the full cobra command tree for a given storage backend.
func NewApp(useName, longDesc string, backend StorageBackend) *App {
	a := &App{
		Version:   "dev",
		BuildTime: "unknown",
		GitCommit: "unknown",
		backend:   backend,
	}

	// Extract git commit from build info
	if buildInfo, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range buildInfo.Settings {
			if setting.Key == "vcs.revision" {
				a.GitCommit = setting.Value
				break
			}
		}
	}

	// Root command
	a.root = &cobra.Command{
		Use:   useName,
		Short: "TaskTitan Sync Server",
		Long:  longDesc,
	}

	cobra.OnInitialize(a.initConfig)
	a.root.PersistentFlags().StringVar(&a.cfgFile, "config", "", "config file (default is ./config.yaml)")

	// Version command
	a.root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Run: func(_ *cobra.Command, _ []string) {
			fmt.Printf("TaskChampion Sync Server (%s)\n", backend.Name)
			fmt.Printf("Version:    %s\n", a.Version)
			fmt.Printf("Build Time: %s\n", a.BuildTime)
			fmt.Printf("Git Commit: %s\n", a.GitCommit)
		},
	})

	// Serve command
	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: fmt.Sprintf("Start the sync server with %s backend", backend.Name),
		Long: fmt.Sprintf(`Start the TaskChampion sync server with the specified configuration.
The server will listen on the configured addresses and handle sync requests using %s for storage.`, backend.Name),
		RunE: a.runServe,
	}

	// Common flags
	serveCmd.Flags().StringSlice("listen", []string{}, "Listen addresses (can be specified multiple times)")
	serveCmd.Flags().Bool("create-clients", true, "Enable automatic client creation")
	serveCmd.Flags().StringSlice("allow-client-id", []string{}, "Allow specific client UUIDs (can be specified multiple times)")
	serveCmd.Flags().Int("snapshot-days", 14, "Days between snapshot requests")
	serveCmd.Flags().Int("snapshot-versions", 100, "Versions between snapshot requests")
	serveCmd.Flags().Int("max-body-size", 104857600, "Maximum request body size in bytes")
	serveCmd.Flags().String("log-format", "text", "Log format: text or json")
	serveCmd.Flags().String("log-level", "info", "Log level: debug, info, warn, error")

	// Bind common flags to viper
	viper.BindPFlag("server.listen_addrs", serveCmd.Flags().Lookup("listen"))
	viper.BindPFlag("server.create_clients", serveCmd.Flags().Lookup("create-clients"))
	viper.BindPFlag("server.allow_client_ids", serveCmd.Flags().Lookup("allow-client-id"))
	viper.BindPFlag("snapshot.days", serveCmd.Flags().Lookup("snapshot-days"))
	viper.BindPFlag("snapshot.versions", serveCmd.Flags().Lookup("snapshot-versions"))
	viper.BindPFlag("server.max_body_size", serveCmd.Flags().Lookup("max-body-size"))
	viper.BindPFlag("logging.format", serveCmd.Flags().Lookup("log-format"))
	viper.BindPFlag("logging.level", serveCmd.Flags().Lookup("log-level"))

	// Storage-specific flags
	backend.SetupFlags(serveCmd)

	a.root.AddCommand(serveCmd)

	return a
}

// Execute runs the CLI application.
func (a *App) Execute() error {
	return a.root.Execute()
}

func (a *App) initConfig() {
	if a.cfgFile != "" {
		viper.SetConfigFile(a.cfgFile)
	}
}

func (a *App) runServe(_ *cobra.Command, _ []string) error {
	cfg, err := config.Load(a.cfgFile)
	if err != nil {
		return err
	}

	if a.backend.Prepare != nil {
		if err := a.backend.Prepare(cfg); err != nil {
			return err
		}
	}

	slog.Info(fmt.Sprintf("Starting TaskChampion Sync Server (%s)", a.backend.Name),
		"version", a.Version,
	)

	return RunServe(cfg, a.backend.NewStorage)
}
