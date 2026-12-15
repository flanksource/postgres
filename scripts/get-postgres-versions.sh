#!/bin/bash
set -euo pipefail
image=${1:?provide the built PostgreSQL image}
for major in 16 17 18 19; do
    binary="/usr/lib/postgresql/$major/bin/postgres"
    output=$(docker run --rm --entrypoint "$binary" "$image" --version)
    if [[ ! $output =~ ^postgres\ \(PostgreSQL\)\ ($major\.[0-9]+)($|[[:space:]]) ]]; then
        echo "Invalid version for $binary: $output" >&2
        exit 1
    fi
    echo "pg${major}_version=${BASH_REMATCH[1]}"
done
