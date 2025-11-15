#!/bin/sh
set -e

# Print version information if available
echo "TaskTitan Sync Server (SQLite)"
echo "================================"

# Ensure data directory exists and is writable
if [ ! -d "$DATA_DIR" ]; then
    echo "Error: DATA_DIR ($DATA_DIR) does not exist"
    exit 1
fi

if [ ! -w "$DATA_DIR" ]; then
    echo "Error: DATA_DIR ($DATA_DIR) is not writable"
    exit 1
fi

echo "Data directory: $DATA_DIR"
echo "Listen address: $LISTEN"
echo "Auto-create clients: $CREATE_CLIENTS"
echo ""

# Pass through environment variables and execute the binary
exec /app/tasktitan-sync-server "$@"
