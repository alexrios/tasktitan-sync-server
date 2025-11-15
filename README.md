# TaskTitan Sync Server

A Go implementation of the TaskChampion sync protocol for Taskwarrior task synchronization.

## Features

- **Full protocol implementation** - All 4 sync protocol methods
- **SQLite backend** - For single-user or small deployments
- **PostgreSQL backend** - For multi-user deployments with connection pooling
- **UUID v7 support** - Uses time-ordered UUIDs for client and version IDs
- **Docker support** - Production-ready containers for both SQLite and PostgreSQL backends
- **Multi-architecture** - Docker images for linux/amd64 and linux/arm64
- **Flexible configuration** - Support for config files, environment variables, and CLI flags
- **Modern CLI** - Built with Cobra for intuitive command-line interface

**This repository is a work in progress.**

## Installation

Build the SQLite version:
```bash
go build -o tasktitan-sync-server ./cmd/server
```

Build the PostgreSQL version:
```bash
go build -o tasktitan-sync-server-postgres ./cmd/server-postgres
```

### Docker Installation

Pull pre-built images from GitHub Container Registry:

```bash
# SQLite backend
docker pull ghcr.io/alexrios/tasktitan-sync-server:latest

# PostgreSQL backend
docker pull ghcr.io/alexrios/tasktitan-sync-server-postgres:latest
```

Or build locally:

```bash
# SQLite backend
docker build -t tasktitan-sync-server -f Dockerfile-sqlite .

# PostgreSQL backend
docker build -t tasktitan-sync-server-postgres -f Dockerfile-postgres .
```

Multi-architecture builds:

```bash
# Build for both amd64 and arm64
docker buildx build --platform linux/amd64,linux/arm64 -t tasktitan-sync-server -f Dockerfile-sqlite .
```

## Usage

The server uses Cobra for its CLI interface and Viper for configuration management.

### Quick Start

Start the SQLite server with default settings:

```bash
tasktitan-sync-server serve
```

Start the PostgreSQL server:

```bash
# Set the database URL via environment variable
export TASKTITAN_STORAGE_DATABASE_URL="postgres://user:password@localhost:5432/tasktitan"
tasktitan-sync-server-postgres serve

# Or via command-line flag
tasktitan-sync-server-postgres serve --database-url "postgres://user:password@localhost:5432/tasktitan"
```

### Docker Quick Start

Run SQLite backend:

```bash
docker run -d \
  -p 8080:8080 \
  -v tasktitan-data:/data \
  -e CREATE_CLIENTS=true \
  ghcr.io/alexrios/tasktitan-sync-server:latest
```

Run PostgreSQL backend with docker-compose:

```bash
docker compose up -d
```

See [docs/docker.md](docs/docker.md) for comprehensive Docker documentation and [docs/deployment.md](docs/deployment.md) for production deployment patterns.

### Commands

#### Serve (SQLite)

Start the SQLite sync server:

```bash
tasktitan-sync-server serve [flags]
```

Flags:
- `--listen strings` - Listen addresses (can be specified multiple times)
- `--data-dir string` - Data directory for SQLite database (default "./data")
- `--create-clients` - Enable automatic client creation (default true)
- `--allow-client-id strings` - Allow specific client UUIDs (can be specified multiple times)
- `--snapshot-days int` - Days between snapshot requests (default 14)
- `--snapshot-versions int` - Versions between snapshot requests (default 100)

#### Serve (PostgreSQL)

Start the PostgreSQL sync server:

```bash
tasktitan-sync-server-postgres serve [flags]
```

Flags:
- `--listen strings` - Listen addresses (can be specified multiple times)
- `--database-url string` - PostgreSQL connection string (required)
- `--create-clients` - Enable automatic client creation (default true)
- `--allow-client-id strings` - Allow specific client UUIDs (can be specified multiple times)
- `--snapshot-days int` - Days between snapshot requests (default 14)
- `--snapshot-versions int` - Versions between snapshot requests (default 100)

#### Version

Print version information:

```bash
tasktitan-sync-server version
# or
tasktitan-sync-server-postgres version
```

### Configuration

Configuration can be provided through three methods (in order of precedence):

1. **Command-line flags** (highest priority)
2. **Environment variables**
3. **Configuration file** (lowest priority)

#### Configuration File

Create a `config.yaml` file for SQLite:

```yaml
server:
  listen_addrs:
    - "127.0.0.1:8080"
  create_clients: true
  allow_client_ids: []

storage:
  type: sqlite
  data_dir: "./data"

snapshot:
  days: 14
  versions: 100
```

Or for PostgreSQL:

```yaml
server:
  listen_addrs:
    - "127.0.0.1:8080"
  create_clients: true
  allow_client_ids: []

storage:
  type: postgres
  database_url: "postgres://user:password@localhost:5432/tasktitan"

snapshot:
  days: 14
  versions: 100
```

Specify a custom config file:

```bash
tasktitan-sync-server serve --config /path/to/config.yaml
# or
tasktitan-sync-server-postgres serve --config /path/to/config.yaml
```

The server looks for config files in:
- `./config.yaml`
- `$HOME/.tasktitan/config.yaml`
- `/etc/tasktitan/config.yaml`

See `config.example.yaml` (SQLite) or `config-postgres.example.yaml` (PostgreSQL) for complete examples.

#### Environment Variables

All configuration options can be set via environment variables with the `TASKTITAN_` prefix:

For SQLite:
```bash
export TASKTITAN_SERVER_LISTEN_ADDRS='["0.0.0.0:8080"]'
export TASKTITAN_STORAGE_TYPE=sqlite
export TASKTITAN_STORAGE_DATA_DIR=/var/lib/tasktitan
export TASKTITAN_SERVER_CREATE_CLIENTS=true
export TASKTITAN_SNAPSHOT_DAYS=30

tasktitan-sync-server serve
```

For PostgreSQL:
```bash
export TASKTITAN_SERVER_LISTEN_ADDRS='["0.0.0.0:8080"]'
export TASKTITAN_STORAGE_TYPE=postgres
export TASKTITAN_STORAGE_DATABASE_URL="postgres://user:password@localhost:5432/tasktitan"
export TASKTITAN_SERVER_CREATE_CLIENTS=true
export TASKTITAN_SNAPSHOT_DAYS=30

tasktitan-sync-server-postgres serve
```

### Examples

#### SQLite: Listen on multiple addresses

```bash
tasktitan-sync-server serve --listen 127.0.0.1:8080 --listen 0.0.0.0:9090
```

#### SQLite: Use client allowlist

```bash
tasktitan-sync-server serve \
  --create-clients=false \
  --allow-client-id 550e8400-e29b-41d4-a716-446655440000 \
  --allow-client-id 6ba7b810-9dad-11d1-80b4-00c04fd430c8
```

#### SQLite: Custom data directory

```bash
tasktitan-sync-server serve --data-dir /var/lib/tasktitan
```

#### PostgreSQL: With connection string

```bash
tasktitan-sync-server-postgres serve \
  --database-url "postgres://user:password@localhost:5432/tasktitan?sslmode=require" \
  --listen 0.0.0.0:8080
```

#### PostgreSQL: With environment variables

```bash
export TASKTITAN_STORAGE_DATABASE_URL="postgres://user:password@localhost:5432/tasktitan"
tasktitan-sync-server-postgres serve
```

#### PostgreSQL: With client allowlist

```bash
tasktitan-sync-server-postgres serve \
  --database-url "postgres://user:password@localhost:5432/tasktitan" \
  --create-clients=false \
  --allow-client-id 550e8400-e29b-41d4-a716-446655440000 \
  --allow-client-id 6ba7b810-9dad-11d1-80b4-00c04fd430c8
```

## Testing

### Running All Tests

Run all tests (SQLite and in-memory):
```bash
go test ./...
```

Or using mise:
```bash
mise run test
```

### Running PostgreSQL Integration Tests

The PostgreSQL tests use [pgtestdb](https://github.com/peterldowns/pgtestdb) with [tern](https://github.com/jackc/tern) migrations for true test isolation. Each test gets its own database instance.

Using mise (recommended):
```bash
mise run test:integration
```

This task will:
1. Start a PostgreSQL container via docker-compose
2. Wait for PostgreSQL to be ready
3. Run all PostgreSQL integration tests in parallel
4. Cleanup the container after tests complete

Manual approach:
```bash
# Start PostgreSQL test server
docker compose -f docker-compose.test.yml up -d

# Run tests
go test -v -parallel 10 ./internal/storage/postgres/...

# Stop test server
docker compose -f docker-compose.test.yml down
```

### Test Features

- **SQLite tests**: Use in-memory databases for fast execution
- **PostgreSQL tests**: Use pgtestdb for isolated test databases
- **Parallel execution**: Tests run concurrently for faster feedback
- **Migration management**: Schema migrations via tern
- **Docker integration**: One-command test execution with mise

## Credits

This project is based on the [taskchampion-sync-server](https://github.com/GothenburgBitFactory/taskchampion-sync-server) protocol specification by GothenburgBitFactory.
