FROM oven/bun:1.4.5@sha256:3aa040e5445efa09d75bb428a64ba50db13e2b3ac9b6b0c7f145615f62b2ee18 AS build
WORKDIR /app
# Keep in sync with the publish job in .github/workflows/release.yml for auth
# component. deploy/images.test.mjs parses these COPY sources and verifies
# the workflow list covers each one (Dockerfile is the single source).
COPY package.json bun.lock ./
COPY frontend/package.json frontend/package.json
COPY extension/package.json extension/package.json
COPY auth/better-auth/package.json auth/better-auth/package.json
RUN bun install --frozen-lockfile
COPY auth/better-auth auth/better-auth
COPY frontend/src/styles frontend/src/styles
COPY frontend/src/components/ui/control-styles.ts frontend/src/components/ui/control-styles.ts
COPY frontend/src/components/ui/brand.ts frontend/src/components/ui/brand.ts
RUN bun --filter @waypoint/auth build

FROM oven/bun:1.4.5-slim@sha256:b780593f3e10918cbdaec3d5a08d52224b9198069a65eb47812085c2ec007643 AS runtime-deps
WORKDIR /app
COPY package.json bun.lock ./
COPY auth/better-auth/package.json auth/better-auth/package.json
# The server imports the shared React-free recipes, so class-variance-authority
# is an identity runtime dependency. Optional framework peers and dev workspaces
# do not belong in the running service.
RUN bun install --frozen-lockfile --production --filter @waypoint/auth --linker=hoisted \
    --omit=optional --omit=peer --no-progress

FROM oven/bun:1.4.5-slim@sha256:b780593f3e10918cbdaec3d5a08d52224b9198069a65eb47812085c2ec007643
WORKDIR /app
COPY --from=runtime-deps --chown=bun:bun /app/node_modules ./node_modules
COPY --from=build --chown=bun:bun /app/auth/better-auth/package.json ./auth/better-auth/package.json
COPY --from=build --chown=bun:bun /app/auth/better-auth/src ./auth/better-auth/src
COPY --from=build --chown=bun:bun /app/auth/better-auth/public ./auth/better-auth/public
COPY --from=build --chown=bun:bun /app/frontend/src/components/ui/control-styles.ts ./frontend/src/components/ui/control-styles.ts
COPY --from=build --chown=bun:bun /app/frontend/src/components/ui/brand.ts ./frontend/src/components/ui/brand.ts
ENV HOST=0.0.0.0 PORT=8000 AUTH_DATABASE=/data/identity.db
USER bun
EXPOSE 8000
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=12 \
  CMD bun -e 'const r = await fetch(`http://127.0.0.1:${process.env.PORT}/healthz`); process.exit(r.ok ? 0 : 1)'
CMD ["bun", "run", "auth/better-auth/src/server.ts"]
