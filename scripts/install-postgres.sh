#!/bin/bash
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
arch=$(dpkg --print-architecture)
case "$PG_VERSION" in
    16|17|18|19) ;;
    *) echo "Unsupported PostgreSQL $PG_VERSION" >&2; exit 1 ;;
esac

apt-get update
apt-get install -y --no-install-recommends ca-certificates curl gnupg locales tzdata jq procps xz-utils zstd
cd /build

download() {
    curl -fSL --retry 3 "$1/$2" -o "$2"
    awk -v file="$2" '$2 == file {print}' /build/packages.sha256 | sha256sum --check -
}

pig="pig_1.14.0-1_${arch}.deb"
download https://github.com/pgsty/pig/releases/download/v1.14.0 "$pig"
apt-get install -y --no-install-recommends "./$pig"
if [[ -f /etc/apt/sources.list.d/pgdg.sources || -f /etc/apt/sources.list.d/pgdg.list ]]; then
    pig repo add pigsty
else
    pig repo add pgdg pigsty
fi
apt-get update --error-on=any
mkdir -p /etc/postgresql-common
echo 'create_main_cluster = false' > /etc/postgresql-common/createcluster.conf
packages=()
for pg in 16 17 18 19; do
    packages+=("postgresql-$pg" "postgresql-client-$pg" "postgresql-$pg-"{partman,pgsodium,pg-jsonschema,pg-hashids,pg-tle,pgjwt,pgvector,cron,pgaudit,repack,hypopg})
    deb="postgresql-$pg-kyber_0.1.1-1_${arch}.deb"
    download https://github.com/reylosql/kyber/releases/download/v0.1.1 "$deb"
    packages+=("./$deb")
done
apt-get install -y --no-install-recommends "${packages[@]}" "$@"
for pg in 16 17 18 19; do
    for ext in kyber pg_stat_statements pg_partman pgsodium pg_jsonschema pg_hashids pg_tle pgjwt vector pg_cron pgaudit pg_repack hypopg; do
        test -s "/usr/share/postgresql/$pg/extension/$ext.control" || { echo "Missing $ext on PostgreSQL $pg" >&2; exit 1; }
    done
done
localedef -i en_US -f UTF-8 en_US.UTF-8
apt-get clean
rm -rf /var/lib/apt/lists/*
