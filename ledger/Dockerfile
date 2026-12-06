FROM golang:1.26-alpine AS builder

ENV GOWORK=off
RUN --mount=type=bind,target=/src \
    --mount=type=tmpfs,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=tmpfs,target=/root/.cache/go-build \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    cd /src && go mod download && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM golang:1.26-alpine AS goose-builder

ENV GOWORK=off
RUN --mount=type=tmpfs,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=tmpfs,target=/root/.cache/go-build \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    CGO_ENABLED=0 GOBIN=/out go install -tags="no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb" \
      -ldflags="-s -w" github.com/pressly/goose/v3/cmd/goose@v3.24.3

FROM alpine:3.23 AS migrate
COPY --from=goose-builder /out/goose /app/goose
COPY --chmod=0444 migrations/*.sql /migrations/
RUN chmod 0755 /migrations
USER 65532:65532
ENTRYPOINT ["/app/goose", "-dir", "/migrations"]

FROM alpine:3.23 AS runner

WORKDIR /app
COPY --from=builder /out/ledger /app/ledger
USER 65532:65532
EXPOSE 50051
ENTRYPOINT ["/app/ledger"]
