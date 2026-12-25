# --- Builder Stage ---
FROM golang:1.27.5-alpine AS builder

WORKDIR /app

# Download dependencies first (layer cache)
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o bin/main cmd/main.go

# --- Final Stage ---
FROM alpine:3.24.4 AS production

# Upgrade base packages first so security fixes published after the base
# image was cut (busybox, openssl, ...) land in our image; then install CA
# certificates for TLS connections (S3, Redis, external APIs) and wget for
# the Docker HEALTHCHECK below.
RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates wget

# Create a non-root user
RUN addgroup -S appgroup && adduser -S -G appgroup appuser

WORKDIR /app

# Copy binary with correct ownership
COPY --from=builder --chown=appuser:appgroup /app/bin/main .

EXPOSE 8080

USER appuser

# Healthcheck — Docker and orchestrators use this for liveness detection.
# /health is registered in main.go.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/bin/sh", "-c", "wget -qO- http://localhost:8080/health || exit 1"]

CMD ["./main"]
