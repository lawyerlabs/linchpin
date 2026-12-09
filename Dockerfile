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
# official pins the licensing authority; ee ships the first-party modules: the assistant, locked until
# email unlock, and Finance (beta), locked until the workspace has a paid entitlement.
# The migrator carries the same modules so their migrations run.
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=linux go build -tags "official ee" -ldflags="-w -s -X main.Version=${VERSION}" -o /api ./cmd/api

# Build the migration tool
RUN CGO_ENABLED=0 GOOS=linux go build -tags "official ee" -ldflags="-w -s" -o /migrate ./cmd/migrate

# License notices for every Go module linked into the shipped binaries (fails if one is missing).
RUN sh scripts/third-party-notices-go.sh /api /migrate > /THIRD_PARTY_NOTICES_GO.txt

# Final stage
FROM alpine:3.25

WORKDIR /app

# Install runtime dependencies
RUN apk add --no-cache ca-certificates tzdata git libstdc++

# Copy binaries from builder
COPY --from=builder /api /app/api
COPY --from=builder /migrate /app/migrate
COPY --from=builder /app/migrations /app/migrations
COPY LICENSE /app/licenses/LICENSE
COPY ee/LICENSE /app/licenses/LICENSE-EE
# The SIL OFL travels with the Newsreader fonts embedded in the Finance PDFs.
COPY ee/finance/internal/pdf/fonts/OFL.txt /app/licenses/LICENSE-FONT-NEWSREADER
COPY --from=builder /THIRD_PARTY_NOTICES_GO.txt /app/licenses/

# Create non-root user. Uploaded files live in /app/data/documents; creating it
# here gives a new named volume mounted there the right owner.
RUN addgroup -g 1000 -S appgroup && \
    adduser -u 1000 -S appuser -G appgroup && \
    mkdir -p /app/data/documents && \
    chown -R appuser:appgroup /app

USER appuser

EXPOSE 8080

CMD ["/app/api"]
