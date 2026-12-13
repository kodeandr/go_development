FROM golang:1.26-alpine AS builder

WORKDIR /src
RUN --mount=type=bind,target=/src \
    --mount=type=cache,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    go mod download && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./gateway ./ledger/cmd/ledger ./auth/cmd/auth && \
    CGO_ENABLED=0 GOBIN=/out go install -tags="no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb" \
      -ldflags="-s -w" github.com/pressly/goose/v3/cmd/goose@v3.24.3

FROM alpine:3.23 AS runtime
WORKDIR /app
USER 65532:65532

FROM runtime AS gateway
COPY --from=builder /out/gateway /app/gateway
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]

FROM runtime AS ledger
COPY --from=builder /out/ledger /app/ledger
EXPOSE 50051 9091
ENTRYPOINT ["/app/ledger"]

FROM runtime AS auth
COPY --from=builder /out/auth /app/auth
EXPOSE 50052
ENTRYPOINT ["/app/auth"]

FROM runtime AS migrate
USER root
WORKDIR /migrations
COPY --from=builder /out/goose /app/goose
COPY --chmod=0444 ledger/migrations/*.sql /migrations/
RUN chmod 0755 /migrations
USER 65532:65532
ENTRYPOINT ["/app/goose"]
CMD ["-dir", "/migrations", "up"]

FROM postgres:16-alpine AS db
COPY --chmod=0555 deploy/init-roles.sh /docker-entrypoint-initdb.d/01-roles.sh
