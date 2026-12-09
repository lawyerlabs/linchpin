# Linchpin Documentation

This directory keeps active product, developer, and operator documentation. Do
not add historical implementation plans or agent-loop notes here; promote
current facts into one of the canonical documents below instead.

## Current State

- [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md) is the concise cap and
  gap summary.
- [Development Status](./DEVELOPMENT_STATUS.md) records verified engineering
  evidence for the current branch.
- [Use Case Coverage](./USE_CASE_COVERAGE.md) maps product use cases to test and
  documentation proof.
- [Architecture](./ARCHITECTURE.md) explains system boundaries, tenant flow, and
  test gates.

## Interfaces

- [API](./API.md) documents HTTP endpoints.
- [CLI](./CLI.md) documents operator commands.
- [Plugins](./PLUGINS.md) documents plugin manifests and runtime behavior.
- [Plugin Builder Guide](./PLUGIN_BUILDER_GUIDE.md) is the build order and release checklist for third-party plugins.
- [Demo E2E Testing](./demo-e2e-testing.md) documents resettable demo coverage.

## Operations And Integrations

- [Self-Hosting](../SELF_HOSTING.md) is the plain-language guide for a firm
  running Linchpin privately on its own server over Tailscale (draft, #209).
- [Install with an AI agent](../INSTALL_WITH_AN_AGENT.md) is the same install,
  written for an AI agent to run on a new or existing server for a
  non-technical user.
- [Deployment](./DEPLOYMENT.md) covers local, Docker, and production operation.

## Generated Files

Swagger/OpenAPI artifacts in this directory are generated from the backend API:

- `docs.go`
- `swagger.json`
- `swagger.yaml`
