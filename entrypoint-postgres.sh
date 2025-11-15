#!/bin/sh
set -e

# Print version information if available
echo "TaskTitan Sync Server (PostgreSQL)"
echo "===================================="

# Validate DATABASE_URL is set
if [ -z "$DATABASE_URL" ]; then
    echo "Error: DATABASE_URL environment variable is required"
    echo "Example: postgresql://user:password@host:5432/database"
    exit 1
fi

echo "Listen address: $LISTEN"
echo "Auto-create clients: $CREATE_CLIENTS"
echo "Database: ${DATABASE_URL%%\?*}" # Print connection string without query params
echo ""

# Pass through environment variables and execute the binary
exec /app/tasktitan-sync-server-postgres "$@"
