# Licensing authority (cmd/licensing). Build from the repository root:
#   docker build -f deploy/licensing/Dockerfile -t linchpin/licensing .
ARG GO_VERSION=1.26
FROM golang:${GO_VERSION}-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /licensing ./cmd/licensing && \
    sh scripts/third-party-notices-go.sh /licensing > /THIRD_PARTY_NOTICES_GO.txt

FROM alpine:3.25
# CA roots for SMTP TLS.
RUN apk add --no-cache ca-certificates && \
    addgroup -g 1000 -S appgroup && adduser -u 1000 -S appuser -G appgroup
COPY --from=builder /licensing /app/licensing
COPY LICENSE /app/licenses/LICENSE
COPY --from=builder /THIRD_PARTY_NOTICES_GO.txt /app/licenses/
USER appuser
ENV LINCHPIN_LICENSING_LISTEN=0.0.0.0:8091
EXPOSE 8091
ENTRYPOINT ["/app/licensing"]
