# VaboBD MCP server for Manufact (REQUIREMENT §12). Build context: repo root
# (pnpm workspace). Manufact: root directory apps/mcp, Dockerfile path
# apps/mcp/Dockerfile — see docs/mcp.md.
FROM node:24-alpine AS build
RUN corepack enable
WORKDIR /repo
COPY pnpm-workspace.yaml pnpm-lock.yaml package.json ./
COPY apps/mcp/package.json apps/mcp/
COPY packages/blocks/package.json packages/blocks/
RUN pnpm install --frozen-lockfile --filter @vabobd/mcp...
COPY packages/blocks packages/blocks
COPY apps/mcp apps/mcp
RUN pnpm --filter @vabobd/mcp build

FROM node:24-alpine
LABEL org.opencontainers.image.source="https://github.com/Seizmann/VaboBD"
ENV NODE_ENV=production
WORKDIR /app
COPY --from=build /repo/apps/mcp/dist/index.js ./index.js
USER node
EXPOSE 8080
CMD ["node", "index.js"]
