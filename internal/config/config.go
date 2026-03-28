package config

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/spf13/viper"
)

// Config holds all configuration for the sync server
type Config struct {
	Server   ServerConfig
	Storage  StorageConfig
	Snapshot SnapshotConfig
	Logging  LoggingConfig
}

// LoggingConfig holds logging configuration
type LoggingConfig struct {
	Format string // "text" or "json"
	Level  string // "debug", "info", "warn", "error"
}

// SlogLevel converts the string level to slog.Level
func (c *LoggingConfig) SlogLevel() slog.Level {
	switch strings.ToLower(c.Level) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ServerConfig holds HTTP server configuration
type ServerConfig struct {
	ListenAddrs       []string
	CreateClients     bool
	AllowClientIDs    []string
	ReadTimeout       int
	WriteTimeout      int
	IdleTimeout       int
	MaxHeaderBytes    int
	MaxBodySize       int64 // Maximum request body size in bytes
	RequestTimeout    int   // HTTP handler timeout in seconds
	ShutdownTimeout   int   // Graceful shutdown timeout in seconds
	BatchDefaultLimit int   // Default batch API limit
	BatchMaxLimit     int   // Maximum batch API limit
}

// StorageConfig holds storage configuration
type StorageConfig struct {
	Type        string // "sqlite" or "postgres"
	DataDir     string // For SQLite
	DatabaseURL string // For PostgreSQL

	// PostgreSQL connection pool settings
	PGMaxConns        int32 // Maximum concurrent connections
	PGMinConns        int32 // Minimum warm connections
	PGMaxConnLifetime int   // Connection recycle interval in seconds
	PGMaxConnIdleTime int   // Idle connection timeout in seconds
}

// SnapshotConfig holds snapshot policy configuration
type SnapshotConfig struct {
	Days     int
	Versions int
}

// Load initializes Viper and loads configuration from file, environment, and flags
func Load(cfgFile string) (*Config, error) {
	// Set defaults
	setDefaults()

	// Read config file if specified
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		// Search for config in common locations
		viper.AddConfigPath(".")
		viper.AddConfigPath("$HOME/.tasktitan")
		viper.AddConfigPath("/etc/tasktitan/")
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
	}

	// Read environment variables
	viper.SetEnvPrefix("TASKTITAN")
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	viper.AutomaticEnv()

	// Read config file (optional, won't error if not found)
	if err := viper.ReadInConfig(); err != nil {
		if _, ok := errors.AsType[viper.ConfigFileNotFoundError](err); !ok {
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
	}

	// Build config using direct Viper access
	cfg := &Config{
		Server: ServerConfig{
			ListenAddrs:       viper.GetStringSlice("server.listen_addrs"),
			CreateClients:     viper.GetBool("server.create_clients"),
			AllowClientIDs:    viper.GetStringSlice("server.allow_client_ids"),
			ReadTimeout:       viper.GetInt("server.read_timeout"),
			WriteTimeout:      viper.GetInt("server.write_timeout"),
			IdleTimeout:       viper.GetInt("server.idle_timeout"),
			MaxHeaderBytes:    viper.GetInt("server.max_header_bytes"),
			MaxBodySize:       viper.GetInt64("server.max_body_size"),
			RequestTimeout:    viper.GetInt("server.request_timeout"),
			ShutdownTimeout:   viper.GetInt("server.shutdown_timeout"),
			BatchDefaultLimit: viper.GetInt("server.batch_default_limit"),
			BatchMaxLimit:     viper.GetInt("server.batch_max_limit"),
		},
		Storage: StorageConfig{
			Type:              viper.GetString("storage.type"),
			DataDir:           viper.GetString("storage.data_dir"),
			DatabaseURL:       viper.GetString("storage.database_url"),
			PGMaxConns:        viper.GetInt32("storage.pg_max_conns"),
			PGMinConns:        viper.GetInt32("storage.pg_min_conns"),
			PGMaxConnLifetime: viper.GetInt("storage.pg_max_conn_lifetime"),
			PGMaxConnIdleTime: viper.GetInt("storage.pg_max_conn_idle_time"),
		},
		Snapshot: SnapshotConfig{
			Days:     viper.GetInt("snapshot.days"),
			Versions: viper.GetInt("snapshot.versions"),
		},
		Logging: LoggingConfig{
			Format: viper.GetString("logging.format"),
			Level:  viper.GetString("logging.level"),
		},
	}

	return cfg, nil
}

// setDefaults sets default values for all configuration options
func setDefaults() {
	// Server defaults
	viper.SetDefault("server.listen_addrs", []string{"127.0.0.1:8080"})
	viper.SetDefault("server.create_clients", true)
	viper.SetDefault("server.allow_client_ids", []string{})
	viper.SetDefault("server.read_timeout", 10)
	viper.SetDefault("server.write_timeout", 10)
	viper.SetDefault("server.idle_timeout", 120)
	viper.SetDefault("server.max_header_bytes", 1048576) // 1MB
	viper.SetDefault("server.max_body_size", 104857600)  // 100MB
	viper.SetDefault("server.request_timeout", 60)
	viper.SetDefault("server.shutdown_timeout", 10)
	viper.SetDefault("server.batch_default_limit", 100)
	viper.SetDefault("server.batch_max_limit", 1000)

	// Storage defaults
	viper.SetDefault("storage.type", "sqlite")
	viper.SetDefault("storage.data_dir", "./data")
	viper.SetDefault("storage.database_url", "")
	viper.SetDefault("storage.pg_max_conns", 20)
	viper.SetDefault("storage.pg_min_conns", 2)
	viper.SetDefault("storage.pg_max_conn_lifetime", 3600)  // 1 hour
	viper.SetDefault("storage.pg_max_conn_idle_time", 1800) // 30 minutes

	// Snapshot defaults
	viper.SetDefault("snapshot.days", 14)
	viper.SetDefault("snapshot.versions", 100)

	// Logging defaults
	viper.SetDefault("logging.format", "text")
	viper.SetDefault("logging.level", "info")
}

// ParseClientIDs converts string UUIDs to uuid.UUID map
func (c *Config) ParseClientIDs() (map[uuid.UUID]bool, error) {
	if len(c.Server.AllowClientIDs) == 0 {
		return nil, nil
	}

	allowlist := make(map[uuid.UUID]bool)
	for _, idStr := range c.Server.AllowClientIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			return nil, fmt.Errorf("invalid client UUID %s: %w", idStr, err)
		}
		allowlist[id] = true
	}
	return allowlist, nil
}
