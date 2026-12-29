# Build stage
FROM golang:1.27-alpine AS builder

WORKDIR /src

# Download dependencies first for better layer caching.
COPY go.mod go.sum ./
RUN go mod download

# Copy source code and build a static binary.
COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/llm-gateway \
    ./cmd/api

# Runtime stage
FROM alpine:3.21

# ca-certificates is required for HTTPS calls to OpenAI, Anthropic, and Gemini APIs.
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S appgroup \
    && adduser -S appuser -G appgroup

WORKDIR /app

COPY --from=builder /out/llm-gateway /app/llm-gateway
RUN chown appuser:appgroup /app/llm-gateway

USER appuser

ENV APP_ENV=production \
    APP_PORT=8082

EXPOSE 8082

HEALTHCHECK --interval=15s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -qO- http://127.0.0.1:${APP_PORT}/health/live || exit 1

ENTRYPOINT ["/app/llm-gateway"]
