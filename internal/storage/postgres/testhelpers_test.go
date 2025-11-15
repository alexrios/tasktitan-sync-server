package postgres

import (
	"embed"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // Required for pgtestdb
	"github.com/peterldowns/pgtestdb"
	"github.com/peterldowns/pgtestdb/migrators/ternmigrator"
	"github.com/stretchr/testify/require"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// newTestDB creates a fresh test database with schema applied via tern migrations
func newTestDB(t *testing.T) *Storage {
	t.Helper()
	ctx := t.Context()

	// Configure pgtestdb to use pgx driver
	conf := pgtestdb.Config{
		DriverName: "pgx",
		User:       "postgres",
		Password:   "password",
		Host:       "localhost",
		Port:       "5433",
		Options:    "sslmode=disable",
	}

	// Create tern migrator with embedded filesystem
	migrator := ternmigrator.New("migrations", ternmigrator.WithFS(migrationsFS))

	// Use Custom to get database config (returns URL, not *sql.DB)
	dbConfig := pgtestdb.Custom(t, conf, migrator)

	// Create storage using the test database URL
	storage, err := New(ctx, dbConfig.URL())
	require.NoError(t, err)

	// Cleanup on test end
	t.Cleanup(func() {
		storage.Close()
	})

	return storage
}
