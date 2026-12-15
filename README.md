# PostgreSQL with Extensions and Auto-Upgrades

PostgreSQL distribution with automatic version upgrades, password recovery, performance auto-tuning, and bundled extensions including Kyber. Optimized for Kubernetes deployments.

## Key Features

- **Automatic PostgreSQL upgrades** - Handles upgrade paths from 16→17→18→19 using pg_upgrade
- **Password recovery** - Reset passwords without data loss using single-user mode in init containers
- **PgTune auto-configuration** - Calculates optimal settings based on container memory/CPU limits
- **Bundled extensions** - pgvector, pgsodium, pgjwt, pgaudit, pg_cron, and more included
- **Connection pooling** - PgBouncer integrated with transaction pooling mode
- **REST API** - PostgREST generates RESTful APIs from database schema
- **Backup integration** - WAL-G configured for S3/GCS/Azure backups
- **Helm charts** - Kubernetes deployment with StatefulSets, probes, and PVCs

## ⚠️ Breaking Change: Security Update

**Version 2.x** introduces a security improvement where the container now runs as the `postgres` user (UID 999) by default instead of root. This follows container security best practices and reduces the attack surface.

### What Changed

- **Previous behavior**: Container ran as root user
- **New behavior**: Container runs as `postgres` user (UID 999) by default
- **Impact**: Existing volumes with incorrect ownership will cause permission errors

### Migration Guide

#### For Docker Users

If you encounter permission errors after upgrading, fix volume ownership:

```bash
# Check current volume ownership
docker run --rm -v your-volume:/data alpine ls -la /data

# Fix permissions (if owned by root or other user)
docker run --rm --user root -v your-volume:/data alpine chown -R 999:999 /data

# Then start normally (will run as postgres user)
docker run -v your-volume:/var/lib/postgresql/data flanksource/postgres:19
```

**Recommended**: Use named volumes (Docker handles permissions automatically):

```bash
docker run -d \
  -v pgdata:/var/lib/postgresql/data \
  -e PGPASSWORD=mypassword \
  ghcr.io/flanksource/postgres:19
```

#### For Kubernetes Users

Add `securityContext` to your Pod/StatefulSet spec:

```yaml
apiVersion: v1
kind: Pod
spec:
  securityContext:
    runAsUser: 999
    runAsGroup: 999
    fsGroup: 999  # Ensures PVC is owned by postgres
  containers:
  - name: postgres
    image: ghcr.io/flanksource/postgres:19
    volumeMounts:
    - name: pgdata
      mountPath: /var/lib/postgresql/data
```

#### Permission Fix Mode

If you need to fix permissions on existing volumes, temporarily run as root:

```bash
# Run once as root to fix permissions
docker run --user root \
  -v your-volume:/var/lib/postgresql/data \
  ghcr.io/flanksource/postgres:19

# Container will detect wrong ownership, fix it, and exit
# Then restart without --user flag (runs as postgres by default)
docker run -v your-volume:/var/lib/postgresql/data \
  ghcr.io/flanksource/postgres:19
```

#### Validation

Use `--dry-run` to validate permissions before starting:

```bash
docker run --rm \
  -v your-volume:/var/lib/postgresql/data \
  --entrypoint postgres-cli \
  ghcr.io/flanksource/postgres:19 \
  auto-start --dry-run --data-dir /var/lib/postgresql/data
```

### Why This Change?

- **Security**: Running as non-root reduces attack surface and follows least-privilege principle
- **Compliance**: Aligns with container security best practices and PodSecurityStandards
- **Consistency**: Matches official PostgreSQL Docker image behavior

## Quick Start

### Helm (Kubernetes)

```bash
# Add repository
helm repo add flanksource https://flanksource.github.io/charts
helm repo update

# Install
helm install my-postgres flanksource/postgres \
  --set database.password=your-password
```

### Docker

```bash
docker run -d \
  -e PGPASSWORD=mypassword \
  -p 5432:5432 \
  ghcr.io/flanksource/postgres:19
```

### CLI

```bash
# Install
go install github.com/flanksource/postgres/cmd@latest

# Generate configuration
postgres-cli generate conf --memory=4GB --connections=200
```

## Images and upgrades

Every AMD64 and ARM64 image contains PostgreSQL 16 through 19. The tag selects the default major. Set `PG_VERSION` explicitly to pin another supported major. Mount the cluster at `/var/lib/postgresql/data` for all versions.

| Image tag | Supported source majors |
| --- | --- |
| `16` | 16 |
| `17` | 16, 17 |
| `18` | 16, 17, 18 |
| `19`, `latest` | 16, 17, 18, 19 |

**Before upgrading**, take an independent backup and verify available disk space for a backup and a working copy. Use a previous release to upgrade PostgreSQL 14 or 15 to 16 or 17 before switching to this image. Older clusters and downgrades are rejected.

The entrypoint reads the cluster's `PG_VERSION`, backs up the original files in `backups/data-<major>` under the data directory, and runs `pg_upgrade --check` and `pg_upgrade` for each intermediate major. It preserves the source checksum setting across the PostgreSQL 18 default change. A failed upgrade requires inspection before retrying. Existing backups are never overwritten.

Set `UPGRADE_ONLY=true` to exit before the final server starts. Use `bash test/image.sh` after `make build` to exercise all six upgrade paths and all four fresh installations in disposable containers.

## Bundled extensions

| Availability on 16–19 | SQL extension names |
| --- | --- |
| Created in the initial database | `pg_stat_statements`, `pgsodium` |
| Available on demand | `kyber`, `vector` (pgvector), `pg_repack`, `hypopg`, `pg_partman`, `pg_jsonschema`, `pg_hashids`, `pgjwt` |
| Preload before creating | `pg_cron`, `pgaudit`, `pg_tle` |

For server-managed pgsodium keys, configure a durable key provider and `pgsodium.getkey_script` before preloading pgsodium. The image does not generate a server key.

### Live queries with Kyber

[Kyber 0.1.1](https://github.com/reylosql/kyber/releases/tag/v0.1.1) is a preview. PostgreSQL 16–18 require logical WAL at startup. PostgreSQL 19 can activate logical WAL on the first subscription. The image leaves the server default unchanged.

```bash
docker run -d --name live-db -e POSTGRES_PASSWORD ghcr.io/flanksource/postgres:19 -c wal_level=logical
docker exec -it live-db psql -U postgres
```

Run these statements in psql as a superuser in the database you want to watch. Each command commits separately.

```sql
CREATE EXTENSION kyber;
CREATE TABLE scores (id integer PRIMARY KEY, points integer);
INSERT INTO scores VALUES (1, 100);
SELECT id, epoch FROM kyber.subscribe(42, 'SELECT id, points FROM scores ORDER BY id') \gset
SELECT seq FROM kyber.next(42, 0, 10000, :epoch) \gset
UPDATE scores SET points = 250 WHERE id = 1;
SELECT body FROM kyber.next(42, :seq, 10000, :epoch);
SELECT kyber.unsubscribe(:id);
```

## Automatic Performance Tuning

The container detects resource limits and configures PostgreSQL accordingly:

### Configuration Algorithm

| Parameter | Calculation | Example (8GB RAM) |
|-----------|-------------|-------------------|
| `shared_buffers` | 25% of RAM | 2GB |
| `effective_cache_size` | 75% of RAM | 6GB |
| `work_mem` | RAM × 0.5% ÷ max_connections | 40MB |
| `maintenance_work_mem` | 6.25% of RAM | 512MB |
| `wal_buffers` | 3% of shared_buffers | 64MB |
| `max_wal_size` | 2GB default | 2GB |

### Resource Detection

```yaml
# Kubernetes
resources:
  limits:
    memory: 8Gi    # Triggers auto-configuration
    cpu: 4

# Docker
docker run --memory="8g" --cpus="4" ...
```

### Manual Override

```yaml
database:
  config:
    shared_buffers: "4GB"        # Override calculated value
    max_connections: "200"       # Set explicitly
```

## Password Reset

Password recovery without data loss:

### Kubernetes

```bash
helm upgrade my-postgres flanksource/postgres \
  --set database.resetPassword=true \
  --set database.password=new-password \
  --reuse-values
```

### Docker

```bash
docker run --rm \
  -v postgres_data:/var/lib/postgresql/data \
  -e RESET_PASSWORD=true \
  -e PGPASSWORD=new-password \
  ghcr.io/flanksource/postgres:19
```

### Implementation

1. Starts PostgreSQL in single-user mode
2. Updates password in pg_authid
3. Restarts in normal multi-user mode
4. No downtime for existing connections

## Kubernetes Deployment

### values.yaml

```yaml
version: "19"
image:
  tag: "19"
autoUpgrade:
  enabled: true

resources:
  limits:
    cpu: 4
    memory: 8Gi
  requests:
    cpu: 2
    memory: 4Gi

persistence:
  size: 100Gi
  storageClass: fast-ssd

```

### Deploy

```bash
helm install my-postgres flanksource/postgres -f values.yaml
```

### Upgrade PostgreSQL Version

```bash
helm upgrade my-postgres flanksource/postgres \
  --set-string version=19 --set-string image.tag=19 \
  --reuse-values

kubectl rollout restart statefulset/my-postgres
```


## Configuration

### Environment Variables

#### PostgreSQL Core Settings

| Variable | Description | Default | Example |
|----------|-------------|---------|---------|
| `PG_VERSION` | Target PostgreSQL version (16-19) | `19` | `16` |
| `PGDATA` | PostgreSQL data directory | `/var/lib/postgresql/data` | Custom path |
| `POSTGRES_DB` | Default database name | `postgres` | `myapp` |
| `POSTGRES_USER` | Database superuser username | `postgres` | `admin` |
| `PGPASSWORD` | Database password (direct) | - | `mySecurePassword` |
| `PGPASSWORD_FILE` | Path to file containing password | - | `/run/secrets/db_password` |


#### Auto-Configuration

| Variable | Description | Default | Values |
|----------|-------------|---------|--------|
| `PG_TUNE` | Alias for PGCONFIG_AUTO_TUNE | `true` | `true`, `false` |
| `POSTGRES_CLI_ARGS` | Custom postgres-cli arguments | See below | `--dry-run --pg-tune` |
| `UPGRADE_ONLY` | Exit after upgrade (no start) | `false` | `true`, `false` |

#### Performance Tuning (pg_tune)

| Variable | Description | Default | Example |
|----------|-------------|---------|---------|
| `PG_TUNE_MAX_CONNECTIONS` | Override max connections | Auto-calculated | `200` |
| `PG_TUNE_MEMORY` | Override memory in MB | Auto-detected | `8192` |
| `PG_TUNE_CPUS` | Override CPU count | Auto-detected | `4` |
| `PG_AUTH_METHOD` | Authentication method | `scram-sha-256` | `md5`, `trust` |



## postgres-cli Reference

The `postgres-cli` tool provides comprehensive PostgreSQL management. It's included in the Docker image and can be installed standalone.

### Installation

```bash
# Install CLI tool
go install github.com/flanksource/postgres/cmd@latest

# Or use Docker image
docker run --rm --entrypoint postgres-cli ghcr.io/flanksource/postgres:19 --help
```

### Global Flags

Available for all commands:

| Flag | Short | Description | Default | Example |
|------|-------|-------------|---------|---------|
| `--username` | `-U` | PostgreSQL username | `postgres` or `$PG_USER` | `-U admin` |
| `--password` | `-W` | PostgreSQL password | `$PGPASSWORD` or `$PGPASSWORD_FILE` | `-W mypass` |
| `--database` | `-d` | Database name | `postgres` or `$PG_DATABASE` | `-d myapp` |
| `--host` | | PostgreSQL host | `localhost` or `$PG_HOST` | `--host db.example.com` |
| `--port` | `-p` | PostgreSQL port | `5432` or `$PG_PORT` | `-p 5433` |
| `--data-dir` | | Data directory path | `$PGDATA` or auto-detected | `--data-dir /pgdata` |
| `--bin-dir` | | PostgreSQL binary directory | Auto-detected | `--bin-dir /usr/lib/postgresql/19/bin` |
| `--config` | `-c` | Configuration file path | - | `-c /etc/postgresql.conf` |
| `--locale` | | Database locale | `C` | `--locale en_US.UTF-8` |
| `--encoding` | | Database encoding | `UTF8` | `--encoding UTF8` |
| `--dry-run` | | Simulate without changes | `false` | `--dry-run` |

### Commands

#### auto-start

Automatically start PostgreSQL with optional pre-start tasks.

```bash
postgres-cli auto-start [flags]
```

**Flags:**

| Flag | Description | Default |
|------|-------------|---------|
| `--auto-init` | Initialize database if not exists | `true` |
| `--auto-upgrade` | Upgrade PostgreSQL if version mismatch | `true` |
| `--auto-reset-password` | Reset password on startup | `true` |
| `--pg-tune` | Run pg_tune optimization | `true` |
| `--upgrade-to <N>` | Target PostgreSQL version | `0` (default 19) |
| `--max-connections` | Max connections for pg_tune | `0` (auto-calculate) |
| `--memory` | Override memory in MB | `0` (auto-detect) |
| `--cpus` | Override CPU count | `0` (auto-detect) |
| `--type` | Database type for pg_tune | `web` |
| `--auth-method` | pg_hba.conf auth method | `scram-sha-256` |

**Examples:**

```bash
# Start with all auto features
postgres-cli auto-start

# Initialize new database and start
postgres-cli auto-start --auto-init

# Upgrade to version 19 without starting
postgres-cli auto-start --upgrade-to=19 --dry-run

# Start with custom tuning
postgres-cli auto-start --pg-tune --max-connections=200 --memory=8192
```

#### server Commands

Manage PostgreSQL server instances:

```bash
postgres-cli server <subcommand> [flags]
```

**Subcommands:**

| Command | Description |
|---------|-------------|
| `status` | Show comprehensive PostgreSQL status |
| `health` | Perform health check |
| `start` | Start PostgreSQL server |
| `stop` | Stop PostgreSQL server gracefully |
| `restart` | Restart PostgreSQL server |
| `initdb` | Initialize PostgreSQL data directory |
| `reset-password` | Reset PostgreSQL superuser password |
| `upgrade` | Upgrade PostgreSQL to target version |
| `backup` | Create PostgreSQL backup using pg_dump |
| `sql` | Execute SQL query |

**Examples:**

```bash
# Check PostgreSQL status
postgres-cli server status

# Initialize new cluster
postgres-cli server initdb --data-dir=/pgdata

# Reset password
postgres-cli server reset-password --password=newpass

# Upgrade to version 19
postgres-cli server upgrade --target-version=19

# Execute SQL query
postgres-cli server sql --query="SELECT version();"

# Execute SQL from file
postgres-cli server sql --file=/path/to/script.sql
```

#### version

Show version information:

```bash
postgres-cli version
```

### Usage Examples

#### Docker Container Usage

The docker-entrypoint.sh automatically calls `postgres-cli auto-start`:

```bash
# Default behavior (all features enabled)
docker run ghcr.io/flanksource/postgres:19

# Custom postgres-cli arguments
docker run -e POSTGRES_CLI_ARGS="--pg-tune --dry-run" \
  ghcr.io/flanksource/postgres:19

# Upgrade only (no start)
docker run -e UPGRADE_ONLY=true \
  -v pgdata:/var/lib/postgresql/data \
  ghcr.io/flanksource/postgres:19
```

#### Standalone CLI Usage

```bash
# Check status of local PostgreSQL
postgres-cli server status --data-dir=/var/lib/postgresql/data

# Upgrade local PostgreSQL installation
postgres-cli server upgrade \
  --target-version=19 \
  --data-dir=/var/lib/postgresql/data

# Generate optimized configuration
postgres-cli auto-start \
  --pg-tune \
  --memory=8192 \
  --max-connections=200 \
  --dry-run

# Connect to remote PostgreSQL
postgres-cli server sql \
  --host=db.example.com \
  --port=5432 \
  --username=admin \
  --query="SELECT count(*) FROM users;"
```

#### Password Management

```bash
# Reset password using environment variable
export PGPASSWORD=oldpass
export POSTGRES_PASSWORD=newpass
postgres-cli server reset-password

# Reset password using file
echo "newpassword" > /tmp/password
postgres-cli server reset-password \
  --password=$(cat /tmp/password)
rm /tmp/password

# Reset via auto-start
postgres-cli auto-start --auto-reset-password
```



## Documentation

- [Contributing Guide](CONTRIBUTING.md) - Development setup and guidelines
- [Helm Chart Documentation](chart/README.md) - Chart configuration details
- [Extension Examples](docs/extensions.md) - Extension usage
- [Migration Guide](docs/migration.md) - Migrating from other distributions

## Support

- [GitHub Issues](https://github.com/flanksource/postgres/issues)
- [GitHub Discussions](https://github.com/flanksource/postgres/discussions)
- Security: security@flanksource.com

## License

Apache License 2.0. See [LICENSE](LICENSE) for details.
