ARG BUN_VERSION=1.4.5
FROM oven/bun:${BUN_VERSION}-alpine AS bun

FROM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS build
ARG VITE_APP_BASEPATH=/

# Bun owns installs and script orchestration; Node stays as the runtime that
# executes the toolchain bins (vite, orval), identical to local dev.
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun

WORKDIR /build

COPY package.json bun.lock ./
COPY frontend/package.json ./frontend/package.json
COPY extension/package.json ./extension/package.json
COPY auth/better-auth/package.json ./auth/better-auth/package.json
RUN bun install --frozen-lockfile --no-progress

COPY frontend/ ./frontend/
# Frontend scripts carry no pre-hooks: generate the API client explicitly so
# the image never uses a stale generated tree. Refresh the snapshot itself
# with `bun --filter ./frontend openapi:refresh` whenever the backend API changes.
RUN bun --filter ./frontend api:generate && (cd frontend && bun check) && VITE_APP_BASEPATH=${VITE_APP_BASEPATH} bun --filter ./frontend build

FROM nginx:1.31.10-alpine

ENV BACKEND_URL=http://backend:8787 \
    NGINX_ENVSUBST_FILTER=^BACKEND_URL$

COPY frontend/nginx.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /build/frontend/dist /usr/share/nginx/html

# Port 81 serves the optional browser-facing provider alias. It must stay
# loopback-only: publish port 80 only and never map 81 beyond 127.0.0.1.
EXPOSE 80 81

HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=6 \
    CMD wget -q -O /dev/null http://127.0.0.1/ \
      && wget -q -O /dev/null http://127.0.0.1:81/__gateway_healthz || exit 1
