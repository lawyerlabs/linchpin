# Build stage
ARG GO_VERSION=1.26
FROM golang:${GO_VERSION}-alpine AS builder

WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates tzdata

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Generate swagger docs
RUN go install github.com/swaggo/swag/cmd/swag@latest && \
    swag init -g cmd/api/main.go -o docs --parseDependency --parseInternal

# Build the API server. Release builds pass --build-arg VERSION=<semver>.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s -X main.Version=${VERSION}" -o /api ./cmd/api

# Build the migration tool
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /migrate ./cmd/migrate

# License notices for every Go module linked into the shipped binaries (fails if one is missing).
RUN sh scripts/third-party-notices-go.sh /api /migrate > /THIRD_PARTY_NOTICES_GO.txt

# Bundle the private task server for the internal chat client.
FROM oven/bun:1-alpine AS chat-tools
WORKDIR /tools
COPY mcp-server/package.json mcp-server/bun.lock ./
RUN bun install --frozen-lockfile
COPY mcp-server/src ./src
COPY scripts/third-party-notices-js.ts /scripts/
RUN bun build src/chat.ts --target=bun --outfile=chat.js --metafile=meta.json && \
    bun /scripts/third-party-notices-js.ts meta.json node_modules > THIRD_PARTY_NOTICES_JS.txt

# Final stage
FROM alpine:3.25

WORKDIR /app

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata git libstdc++

# Copy binaries from builder
COPY --from=chat-tools /usr/local/bin/bun /usr/local/bin/bun
COPY --from=chat-tools /tools/chat.js /app/mcp-server/src/chat.ts
COPY --from=builder /api /app/api
COPY --from=builder /migrate /app/migrate
COPY --from=builder /app/migrations /app/migrations
COPY LICENSE /app/licenses/LICENSE
COPY --from=builder /THIRD_PARTY_NOTICES_GO.txt /app/licenses/
COPY --from=chat-tools /tools/THIRD_PARTY_NOTICES_JS.txt /app/licenses/

# Create non-root user. Uploaded files live in /app/data/documents; creating it
# here gives a new named volume mounted there the right owner.
RUN addgroup -g 1000 -S appgroup && \
    adduser -u 1000 -S appuser -G appgroup && \
    mkdir -p /app/data/documents && \
    chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

CMD ["/app/api"]
