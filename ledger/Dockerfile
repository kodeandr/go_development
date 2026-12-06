FROM golang:1.26-alpine AS builder

ENV GOWORK=off
WORKDIR /src/ledger
COPY ledger/go.mod ledger/go.sum ./
RUN --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    go mod download

COPY ledger/ ./
RUN --network=none CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ledger ./cmd/ledger

FROM alpine:3.23 AS runner

WORKDIR /app
COPY --from=builder /out/ledger /app/ledger
USER 65532:65532
EXPOSE 8081
ENTRYPOINT ["/app/ledger"]
