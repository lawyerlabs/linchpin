# Build stage - use Bun for fast dependency installation and build
FROM oven/bun:1-alpine AS builder

WORKDIR /app

# Copy package files and lockfile
COPY package.json bun.lock bunfig.toml ./
COPY patches ./patches

# Install dependencies
RUN bun install --frozen-lockfile

# Copy source code
COPY . .

# Build the application. Finance routes are no longer in the frontend, so the build is practice-only.
RUN bun run build

# Runtime dependencies stage. package.json "dependencies" lists only what the built server imports at runtime;
# compilers and packages the build bundles into the app are devDependencies. Bun stays in this stage.
FROM oven/bun:1-alpine AS runtime-deps

WORKDIR /app
COPY package.json bun.lock bunfig.toml ./
COPY patches ./patches
RUN bun install --production --frozen-lockfile

# Production stage - use Node.js for runtime (adapter-node output)
FROM node:22-alpine

WORKDIR /app

# Copy the built application and its runtime dependencies
COPY --from=builder /app/build ./build
COPY --from=builder /app/package.json ./
COPY --from=runtime-deps /app/node_modules ./node_modules

# Use the built-in node user (already exists in node:alpine)
USER node

EXPOSE 3000

ENV NODE_ENV=production
ENV PORT=3000

CMD ["node", "build"]
