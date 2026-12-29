# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:22-slim AS build
WORKDIR /src
RUN corepack enable
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY web ./web
RUN pnpm install --frozen-lockfile && pnpm build

FROM caddy:2
COPY deploy/docker/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/web/apps/console/dist /srv
