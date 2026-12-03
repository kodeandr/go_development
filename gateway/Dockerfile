FROM golang:1.26-alpine AS builder

ENV GOWORK=off
WORKDIR /src
COPY gateway/go.mod gateway/go.sum ./gateway/
COPY ledger/go.mod ledger/go.sum ./ledger/
WORKDIR /src/gateway
RUN --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    go mod download

COPY gateway/ /src/gateway/
COPY ledger/ /src/ledger/
RUN --network=none CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.23 AS runner

WORKDIR /app
COPY --from=builder /out/gateway /app/gateway
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
