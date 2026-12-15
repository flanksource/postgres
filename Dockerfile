FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS builder
ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_DATE=unknown
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY pkg ./pkg
COPY schema ./schema
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH go build -mod=readonly \
    -ldflags "-s -w -X main.Version=${VERSION} -X main.GitCommit=${GIT_COMMIT} -X main.BuildDate=${BUILD_DATE}" \
    -o /postgres-cli ./cmd

FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
ARG PG_VERSION=19
ENV PG_VERSION=${PG_VERSION} PGDATA=/var/lib/postgresql/data \
    PG16BIN=/usr/lib/postgresql/16/bin PG17BIN=/usr/lib/postgresql/17/bin \
    PG18BIN=/usr/lib/postgresql/18/bin PG19BIN=/usr/lib/postgresql/19/bin

RUN groupadd --system --gid 999 postgres && \
    useradd --system --uid 999 --gid postgres --home-dir /var/lib/postgresql --shell /bin/bash postgres
RUN --mount=type=bind,source=scripts,target=/build,rw bash /build/install-postgres.sh

ARG EXPECTED_PG_VERSION
RUN if [ -n "$EXPECTED_PG_VERSION" ]; then \
    test "$(/usr/lib/postgresql/$PG_VERSION/bin/postgres --version | cut -d ' ' -f 3)" = "$EXPECTED_PG_VERSION"; fi

ENV LANG=en_US.UTF-8 LANGUAGE=en_US:en LC_ALL=en_US.UTF-8 \
    POSTGRES_DB=postgres POSTGRES_USER=postgres \
    PGCONFIG_AUTO_UPGRADE=true PGCONFIG_AUTO_TUNE=true PG_TUNE=true

COPY --from=builder /postgres-cli /usr/local/bin/postgres-cli
COPY --chmod=755 docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN install -d -o postgres -g postgres /var/lib/postgresql "$PGDATA" /docker-entrypoint-initdb.d /var/run/postgresql
VOLUME /var/lib/postgresql/data
EXPOSE 5432
STOPSIGNAL SIGINT
WORKDIR /var/lib/postgresql
HEALTHCHECK --interval=30s --timeout=30s --start-period=60s --retries=3 CMD pg_isready -U "$POSTGRES_USER"
USER postgres
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
