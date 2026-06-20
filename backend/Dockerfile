# backend/Dockerfile
# ─────────────────────────────────────────────────────────────────────────────
# Multi-stage build — keeps the final image tiny.
#
# Stage 1 (builder): full Go toolchain, compiles the binary
# Stage 2 (runner):  bare Alpine, only the compiled binary
#
# CGO_ENABLED=0 → pure Go, no C compiler needed anywhere.
# -ldflags="-s -w" → strips debug symbols, shrinks binary size.
# ─────────────────────────────────────────────────────────────────────────────

# ── Stage 1: build ────────────────────────────────────────────────────────────
FROM golang:1.22-alpine AS builder

# Install git (needed by go mod for some module fetches)
RUN apk add --no-cache git

WORKDIR /app

# Copy dependency files first so Docker caches this layer.
# Re-downloading modules only happens when go.mod or go.sum changes.
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source code
COPY . .

# Build a statically linked binary — no external runtime dependencies.
RUN CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64 \
    go build \
    -ldflags="-s -w" \
    -o bin/collab-editor-server \
    .

# ── Stage 2: run ─────────────────────────────────────────────────────────────
FROM alpine:3.19

# ca-certificates: needed for any outbound HTTPS calls
# tzdata: correct timestamps in logs
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app

# Copy only the compiled binary from the builder stage
COPY --from=builder /app/bin/collab-editor-server ./server

# Expose the port the Go server listens on
EXPOSE 8080

# Run as non-root user for security
RUN adduser -D -u 1001 appuser
USER appuser

CMD ["./server"]
