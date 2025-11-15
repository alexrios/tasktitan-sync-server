package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resetViper resets viper state between tests
func resetViper() {
	viper.Reset()
}

func TestLoad_Defaults(t *testing.T) {
	resetViper()
	defer resetViper()

	cfg, err := Load("")
	require.NoError(t, err)

	// Verify default values
	assert.Equal(t, []string{"127.0.0.1:8080"}, cfg.Server.ListenAddrs)
	assert.True(t, cfg.Server.CreateClients)
	assert.Empty(t, cfg.Server.AllowClientIDs)
	assert.Equal(t, 10, cfg.Server.ReadTimeout)
	assert.Equal(t, 10, cfg.Server.WriteTimeout)
	assert.Equal(t, 120, cfg.Server.IdleTimeout)
	assert.Equal(t, 1048576, cfg.Server.MaxHeaderBytes)

	assert.Equal(t, "sqlite", cfg.Storage.Type)
	assert.Equal(t, "./data", cfg.Storage.DataDir)
	assert.Empty(t, cfg.Storage.DatabaseURL)

	assert.Equal(t, 14, cfg.Snapshot.Days)
	assert.Equal(t, 100, cfg.Snapshot.Versions)
}

func TestLoad_FromConfigFile(t *testing.T) {
	resetViper()
	defer resetViper()

	// Create temporary config file
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")

	configContent := `
server:
  listen_addrs:
    - "0.0.0.0:9000"
    - "0.0.0.0:9001"
  create_clients: false
  allow_client_ids:
    - "550e8400-e29b-41d4-a716-446655440000"
  read_timeout: 20
  write_timeout: 30
  idle_timeout: 300
  max_header_bytes: 2097152

storage:
  type: "postgres"
  data_dir: "/var/lib/tasktitan"
  database_url: "postgresql://user:pass@localhost/db"

snapshot:
  days: 7
  versions: 50
`

	err := os.WriteFile(configFile, []byte(configContent), 0644)
	require.NoError(t, err)

	// Load config from file
	cfg, err := Load(configFile)
	require.NoError(t, err)

	// Verify values from file
	assert.Equal(t, []string{"0.0.0.0:9000", "0.0.0.0:9001"}, cfg.Server.ListenAddrs)
	assert.False(t, cfg.Server.CreateClients)
	assert.Len(t, cfg.Server.AllowClientIDs, 1)
	assert.Equal(t, "550e8400-e29b-41d4-a716-446655440000", cfg.Server.AllowClientIDs[0])
	assert.Equal(t, 20, cfg.Server.ReadTimeout)
	assert.Equal(t, 30, cfg.Server.WriteTimeout)
	assert.Equal(t, 300, cfg.Server.IdleTimeout)
	assert.Equal(t, 2097152, cfg.Server.MaxHeaderBytes)

	assert.Equal(t, "postgres", cfg.Storage.Type)
	assert.Equal(t, "/var/lib/tasktitan", cfg.Storage.DataDir)
	assert.Equal(t, "postgresql://user:pass@localhost/db", cfg.Storage.DatabaseURL)

	assert.Equal(t, 7, cfg.Snapshot.Days)
	assert.Equal(t, 50, cfg.Snapshot.Versions)
}

func TestLoad_FromEnvironment(t *testing.T) {
	resetViper()
	defer resetViper()

	// Set environment variables
	os.Setenv("TASKTITAN_SERVER_LISTEN_ADDRS", "0.0.0.0:8888")
	os.Setenv("TASKTITAN_SERVER_CREATE_CLIENTS", "false")
	os.Setenv("TASKTITAN_STORAGE_DATA_DIR", "/tmp/tasktitan-test")
	os.Setenv("TASKTITAN_SNAPSHOT_DAYS", "21")
	defer func() {
		os.Unsetenv("TASKTITAN_SERVER_LISTEN_ADDRS")
		os.Unsetenv("TASKTITAN_SERVER_CREATE_CLIENTS")
		os.Unsetenv("TASKTITAN_STORAGE_DATA_DIR")
		os.Unsetenv("TASKTITAN_SNAPSHOT_DAYS")
	}()

	cfg, err := Load("")
	require.NoError(t, err)

	// Environment variables should override defaults
	assert.Contains(t, cfg.Server.ListenAddrs[0], "8888")
	assert.False(t, cfg.Server.CreateClients)
	assert.Equal(t, "/tmp/tasktitan-test", cfg.Storage.DataDir)
	assert.Equal(t, 21, cfg.Snapshot.Days)
}

func TestLoad_InvalidConfigFile(t *testing.T) {
	resetViper()
	defer resetViper()

	// Create temporary invalid config file
	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "invalid.yaml")

	invalidContent := `
server:
  listen_addrs: [
    - "incomplete yaml
`

	err := os.WriteFile(configFile, []byte(invalidContent), 0644)
	require.NoError(t, err)

	// Load should fail with invalid YAML
	_, err = Load(configFile)
	assert.Error(t, err)
}

func TestLoad_NonExistentConfigFile(t *testing.T) {
	resetViper()
	defer resetViper()

	// Loading with non-existent file should succeed (falls back to defaults)
	cfg, err := Load("")
	require.NoError(t, err)
	assert.NotNil(t, cfg)
}

func TestParseClientIDs_ValidUUIDs(t *testing.T) {
	cfg := &Config{
		Server: ServerConfig{
			AllowClientIDs: []string{
				"550e8400-e29b-41d4-a716-446655440000",
				"6ba7b810-9dad-11d1-80b4-00c04fd430c8",
				"6ba7b811-9dad-11d1-80b4-00c04fd430c8",
			},
		},
	}

	allowlist, err := cfg.ParseClientIDs()
	require.NoError(t, err)
	assert.Len(t, allowlist, 3)

	// Verify all UUIDs are in the allowlist
	expectedUUID1 := uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")
	expectedUUID2 := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	expectedUUID3 := uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")

	assert.True(t, allowlist[expectedUUID1])
	assert.True(t, allowlist[expectedUUID2])
	assert.True(t, allowlist[expectedUUID3])
}

func TestParseClientIDs_InvalidUUID(t *testing.T) {
	cfg := &Config{
		Server: ServerConfig{
			AllowClientIDs: []string{
				"550e8400-e29b-41d4-a716-446655440000",
				"not-a-valid-uuid",
			},
		},
	}

	_, err := cfg.ParseClientIDs()
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "invalid client UUID")
}

func TestParseClientIDs_EmptyList(t *testing.T) {
	cfg := &Config{
		Server: ServerConfig{
			AllowClientIDs: []string{},
		},
	}

	allowlist, err := cfg.ParseClientIDs()
	require.NoError(t, err)
	assert.Nil(t, allowlist)
}

func TestParseClientIDs_NilList(t *testing.T) {
	cfg := &Config{
		Server: ServerConfig{
			AllowClientIDs: nil,
		},
	}

	allowlist, err := cfg.ParseClientIDs()
	require.NoError(t, err)
	assert.Nil(t, allowlist)
}

func TestSetDefaults(t *testing.T) {
	resetViper()
	defer resetViper()

	setDefaults()

	// Verify all defaults are set
	assert.Equal(t, []string{"127.0.0.1:8080"}, viper.GetStringSlice("server.listen_addrs"))
	assert.True(t, viper.GetBool("server.create_clients"))
	assert.Empty(t, viper.GetStringSlice("server.allow_client_ids"))
	assert.Equal(t, 10, viper.GetInt("server.read_timeout"))
	assert.Equal(t, 10, viper.GetInt("server.write_timeout"))
	assert.Equal(t, 120, viper.GetInt("server.idle_timeout"))
	assert.Equal(t, 1048576, viper.GetInt("server.max_header_bytes"))

	assert.Equal(t, "sqlite", viper.GetString("storage.type"))
	assert.Equal(t, "./data", viper.GetString("storage.data_dir"))
	assert.Empty(t, viper.GetString("storage.database_url"))

	assert.Equal(t, 14, viper.GetInt("snapshot.days"))
	assert.Equal(t, 100, viper.GetInt("snapshot.versions"))
}

func TestConfig_FileOverridesDefaults(t *testing.T) {
	resetViper()
	defer resetViper()

	tmpDir := t.TempDir()
	configFile := filepath.Join(tmpDir, "config.yaml")

	// Override only some values
	configContent := `
server:
  listen_addrs:
    - "0.0.0.0:3000"
snapshot:
  days: 30
`

	err := os.WriteFile(configFile, []byte(configContent), 0644)
	require.NoError(t, err)

	cfg, err := Load(configFile)
	require.NoError(t, err)

	// Overridden values
	assert.Equal(t, []string{"0.0.0.0:3000"}, cfg.Server.ListenAddrs)
	assert.Equal(t, 30, cfg.Snapshot.Days)

	// Default values for non-overridden settings
	assert.True(t, cfg.Server.CreateClients)
	assert.Equal(t, 100, cfg.Snapshot.Versions)
	assert.Equal(t, "sqlite", cfg.Storage.Type)
}
