FROM golang:1.23.3-alpine AS builder

WORKDIR /src

# Cache dependencies separately from application source.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath \
    -ldflags="-s -w" -o /out/server ./cmd/server
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/ops-query ./cmd/ops-query
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -o /out/mcp-client ./cmd/mcp-client

FROM alpine:3.21 AS runtime

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 app \
    && adduser -S -D -H -u 10001 -G app app

WORKDIR /app
COPY --from=builder /out/ /app/
COPY testdata/mock/ /app/testdata/mock/

ENV PORT=8080 \
    GIN_MODE=release \
    DATA_MODE=mock \
    MCP_PATH=/mcp \
    MCP_LISTEN_ADDR=0.0.0.0 \
    MOCK_DATA_DIR=/app/testdata/mock

USER 10001:10001
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/healthz" || exit 1

# MCP_AUTH_TOKEN must be supplied at runtime for non-loopback listening.
ENTRYPOINT ["/app/server"]
