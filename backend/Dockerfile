FROM golang:1.27.5-alpine AS build

WORKDIR /build/backend

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/ \
    ./cmd/server ./cmd/setupdb ./cmd/refreshmodel ./cmd/authzctl

# Independent one-time operator tools. Neither server nor setupdb imports them.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/upgrade-transaction-sim-split ./scripts/one-time/transaction-sim-split
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/upgrade-planned-purchases ./scripts/one-time/planned-purchases
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/simplefin-v2-keys ./scripts/one-time/simplefin-v2-keys
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/prune-noop-checkpoints ./scripts/one-time/noop-checkpoints
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/upgrade-transaction-rename ./scripts/one-time/transaction-rename
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/repair-claimed-posted-time ./scripts/one-time/repair-claimed-posted-time
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/upgrade-statement-closing-day ./scripts/one-time/statement-closing-day
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/upgrade-statement-closing-day-nullable ./scripts/one-time/statement-closing-day-nullable
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/retire-provisional-postings ./scripts/one-time/retire-provisional-postings
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/projection-cache-flat ./scripts/one-time/projection-cache-flat
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/category-reprocess ./scripts/one-time/category-reprocess

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f AS standalone

RUN apk add --no-cache ca-certificates busybox-extras sqlite \
    && addgroup -S -g 10001 app \
    && adduser -S -D -h /home/app -s /bin/sh -u 10001 -G app app \
    && mkdir -p /app /data /home/app/.ssh \
    && chmod 0700 /home/app/.ssh \
    && chown -R app:app /data /home/app

WORKDIR /app

COPY --from=build --chown=app:app /out/ /app/
COPY --chown=app:app deploy/api-boot.sh /app/api-boot.sh
COPY --chown=app:app deploy/migrate.sh /app/migrate.sh
COPY --chown=app:app deploy/analysis-schema.sql /app/analysis-schema.sql
COPY --chown=app:app deploy/one-time/ /app/one-time/
RUN chmod 0555 /app/api-boot.sh /app/migrate.sh /app/one-time/evaluation-outputs/migrate-evaluation-outputs.sh

ENV HOST=0.0.0.0 \
    PORT=8787 \
    NET_WORTH_ESTIMATOR_DB=/data/net-worth-estimator.db

EXPOSE 8787

HEALTHCHECK --interval=10s --timeout=3s --start-period=30s --retries=6 \
    CMD wget -q -O - "http://127.0.0.1:${PORT}/readyz" || exit 1

USER app:app

# CMD lets an operator select a separate maintenance process without rebuilding.
CMD ["/app/server"]

FROM python:3.14-slim@sha256:38252129834048ebaf378a26f982717f92dc6328708291e8638eb3d9c5940e58 AS ml-deps

COPY --from=ghcr.io/astral-sh/uv:0.13.13 /uv /uvx /bin/

WORKDIR /ml
COPY ml/pyproject.toml ml/uv.lock ./
RUN --mount=type=cache,target=/root/.cache/uv,sharing=locked \
    uv venv /opt/venv && \
    uv export --frozen --no-dev --no-hashes --no-emit-project -o /tmp/requirements.txt && \
    uv pip install --python /opt/venv/bin/python --no-cache --compile-bytecode -r /tmp/requirements.txt && \
    rm /tmp/requirements.txt

# Northflank Sandbox packaging only. The default backend image remains Go-only.
FROM python:3.14-slim@sha256:38252129834048ebaf378a26f982717f92dc6328708291e8638eb3d9c5940e58 AS northflank
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates sqlite3 busybox-static \
    && rm -rf /var/lib/apt/lists/* \
    && ln -s /bin/busybox /usr/local/bin/busybox-extras \
    && groupadd -g 10001 app && useradd -u 10001 -g app -m app \
    && mkdir -p /app /data /home/app/.ssh && chmod 0700 /home/app/.ssh \
    && chown -R app:app /data /home/app
WORKDIR /app
COPY --from=ml-deps /opt/venv /opt/venv
# Copy only the runtime binaries the Sandbox needs. refreshmodel and
# upgrade-transaction-rename stay operator-only outside the migration body;
# repair-claimed-posted-time is included because migrate.sh runs it on the
# verified candidate, and category-reprocess because an operator runs it by
# hand against a verified candidate copy on the volume.
COPY --from=standalone --chown=app:app /app/server /app/setupdb /app/authzctl /app/upgrade-transaction-sim-split /app/upgrade-planned-purchases /app/simplefin-v2-keys /app/prune-noop-checkpoints /app/repair-claimed-posted-time /app/upgrade-statement-closing-day /app/upgrade-statement-closing-day-nullable /app/retire-provisional-postings /app/projection-cache-flat /app/category-reprocess /app/api-boot.sh /app/migrate.sh /app/analysis-schema.sql /app/
COPY --from=standalone --chown=app:app /app/one-time/ /app/one-time/
# Runtime imports only server, model, and evidence. Test modules stay out
# of the image.
COPY ml/server.py ml/model.py ml/evidence.py /app/ml/
COPY ml/seed.sqlite3 /app/ml/seed.sqlite3
COPY deploy/northflank/runtime.py /app/northflank-runtime.py
ENV HOST=0.0.0.0 PORT=8787 NET_WORTH_ESTIMATOR_DB=/data/net-worth-estimator.db \
    ML_JUDGMENT_URL=http://127.0.0.1:8766 ML_MODEL_PATH=/data/ml.sqlite3 \
    ML_SEED_PATH=/app/ml/seed.sqlite3 \
    PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 \
    PATH=/opt/venv/bin:$PATH \
    OPENBLAS_NUM_THREADS=1 OMP_NUM_THREADS=1 GOMEMLIMIT=96MiB
USER app:app
EXPOSE 8787
HEALTHCHECK --interval=10s --timeout=3s --start-period=90s --retries=6 \
    CMD python -c 'import os,urllib.request; urllib.request.urlopen("http://127.0.0.1:"+os.environ["PORT"]+"/readyz",timeout=2)'
CMD ["python", "/app/northflank-runtime.py"]

FROM standalone AS default
