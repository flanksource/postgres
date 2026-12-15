#!/bin/bash
set -euo pipefail
image=${IMAGE:-flanksource/postgres:latest}
list=false
if [[ ${1-} == --list ]]; then
    list=true
fi
run_case() {
    if [[ $list == true ]]; then
        echo "$1 $2 $3"
        return
    fi
    echo "Testing PostgreSQL $1 to $2 with checksums $3"
    docker run --rm -i --network none --entrypoint bash \
        -e POSTGRES_USER=owner -e POSTGRES_DB=example -e UPGRADE_ONLY=true \
        -e PG_VERSION="$1" -e TARGET="$2" -e CHECKSUMS="$3" \
        "$image" -s < test/cluster.sh
}
if (( $# >= 2 )); then
    run_case "$1" "$2" "${3:-off}"
    exit
fi
for version in 16 17 18 19; do
    run_case "$version" "$version" default
done
run_case 16 19 default
for source in 16 17 18; do
    for (( target=source+1; target<=19; target++ )); do
        for checksums in on off; do
            run_case "$source" "$target" "$checksums"
        done
    done
done
