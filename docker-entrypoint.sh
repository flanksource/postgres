#!/bin/bash
set -e

case "${PG_VERSION:?PG_VERSION is required}" in
    16|17|18|19) ;;
    *) echo "Unsupported PostgreSQL target $PG_VERSION (supported 16-19)" >&2; exit 1 ;;
esac
if [[ -e "${PGDATA:?PGDATA is required}/PG_VERSION" ]]; then
    current=$(<"$PGDATA/PG_VERSION")
    case "$current" in
        16|17|18|19) ;;
        14|15) echo "Use the previous image to upgrade PostgreSQL $current to 16 or 17 first" >&2; exit 1 ;;
        *) echo "Invalid or unsupported source PostgreSQL $current" >&2; exit 1 ;;
    esac
    if (( current > PG_VERSION )); then
        echo "Cannot downgrade PostgreSQL $current to $PG_VERSION" >&2
        exit 1
    fi
fi

echo "PGDATA is set to: $PGDATA"


# Detect current user
CURRENT_USER=$(id -u)
CURRENT_USER_NAME=$(id -un)

echo "Running as user: $CURRENT_USER_NAME (UID: $CURRENT_USER)"

# Check if running as root (not recommended)
if [ "$CURRENT_USER" = "0" ]; then
    echo "WARNING: Running as root is not recommended for security reasons."
    echo "This mode is only for fixing permission issues."

    # Check if PGDATA exists and has wrong ownership
    if [ -d "$PGDATA" ]; then
        PGDATA_OWNER=$(stat -c '%u' "$PGDATA" 2>/dev/null || stat -f '%u' "$PGDATA" 2>/dev/null || echo "999")
        if [ "$PGDATA_OWNER" != "999" ]; then
            echo "Fixing PGDATA ownership: $PGDATA (currently owned by UID $PGDATA_OWNER)"
            chown -R postgres:postgres "$PGDATA" "$PGCONFIG_CONFIG_DIR" /var/lib/postgresql 2>/dev/null || true
            echo "Permissions fixed. Please restart the container without --user root flag."
            echo "Example: docker run -v <volume>:/var/lib/postgresql/data flanksource/postgres:19"
            exit 0
        fi
    fi

    echo "Continuing as root (not recommended). Consider restarting as postgres user."
fi

export PGBIN=/usr/lib/postgresql/${PG_VERSION}/bin
export PATH="$PGBIN:$PATH"
if [[ -n "$POSTGRES_PASSWORD_FILE" ]]; then
    if [[ -n "$POSTGRES_PASSWORD" ]]; then
        echo "Specify only one of POSTGRES_PASSWORD and POSTGRES_PASSWORD_FILE" >&2
        exit 1
    fi
    POSTGRES_PASSWORD=$(<"$POSTGRES_PASSWORD_FILE")
fi

# Set defaults for PostgreSQL environment variables
POSTGRES_USER="${POSTGRES_USER:-postgres}"
POSTGRES_DB="${POSTGRES_DB:-$POSTGRES_USER}"

if [ ! -f "$PGDATA/PG_VERSION" ]; then
    echo "Initializing database cluster at $PGDATA ..."
    echo "Using POSTGRES_USER: $POSTGRES_USER"

    # Initialize database with specified user and password
    if [ -n "$POSTGRES_PASSWORD" ]; then
        echo "Initializing with password authentication"
        "$PGBIN/initdb" -D "$PGDATA" -U "$POSTGRES_USER" --pwfile=<(printf "%s\n" "$POSTGRES_PASSWORD")
    else
        echo "WARNING: No password set. Initializing without password authentication."
        "$PGBIN/initdb" -D "$PGDATA" -U "$POSTGRES_USER"
    fi

    # Install default extensions
    echo "Installing default extensions..."
    postgres-cli server extensions install pgsodium pg_stat_statements -y --data-dir "$PGDATA"

    # Start PostgreSQL temporarily to create database
    "$PGBIN/pg_ctl" start -D "$PGDATA" --wait

    # Create custom database if specified and different from default
    if [ "$POSTGRES_DB" != "postgres" ]; then
        echo "Creating database: $POSTGRES_DB"
        "$PGBIN/createdb" --username "$POSTGRES_USER" --owner "$POSTGRES_USER" -- "$POSTGRES_DB"
    fi

    for extension in pgsodium pg_stat_statements; do
        "$PGBIN/psql" -X -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -f "/docker-entrypoint-initdb.d/$extension.sql"
    done
    "$PGBIN/pg_ctl" stop -D "$PGDATA" --wait
else
    echo "Database cluster already initialized at $PGDATA with version $current"

fi


# Run postgres-cli auto-start (includes permission checks)
read -ra cli_args <<< "$POSTGRES_CLI_ARGS"
postgres-cli auto-start --create-db="" --upgrade-to="$PG_VERSION" --data-dir "$PGDATA" --report-caller "${cli_args[@]}"


if [ "$UPGRADE_ONLY" = "true" ]; then
    echo "UPGRADE_ONLY is set. Exiting after upgrade."
    exit 0
fi

echo "Starting PostgreSQL $PG_VERSION"

# Start PostgreSQL server
exec "$PGBIN/postgres" "$@"
