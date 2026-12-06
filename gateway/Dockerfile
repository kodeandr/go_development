FROM golang:1.26-alpine AS builder

ENV GOWORK=off
RUN --mount=type=bind,target=/src \
    --mount=type=tmpfs,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=tmpfs,target=/root/.cache/go-build \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    cd /src/gateway && go mod download && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/gateway .

FROM alpine:3.23 AS runner

WORKDIR /app
COPY --from=builder /out/gateway /app/gateway
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
