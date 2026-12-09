FROM python:3.14-slim AS ml-deps

COPY --from=ghcr.io/astral-sh/uv:0.13.13 /uv /uvx /bin/

WORKDIR /app
COPY ml/pyproject.toml ml/uv.lock ./
RUN --mount=type=cache,target=/root/.cache/uv \
    uv venv /opt/venv && \
    uv export --frozen --no-dev --no-hashes --no-emit-project -o /tmp/requirements.txt && \
    uv pip install --python /opt/venv/bin/python --no-cache --compile-bytecode -r /tmp/requirements.txt && \
    rm /tmp/requirements.txt

FROM python:3.14-slim

WORKDIR /app
COPY --from=ml-deps /opt/venv /opt/venv
COPY ml/*.py ./
RUN mkdir -p /data
ENV ML_MODEL_PATH=/data/ml.sqlite3 \
    PYTHONUNBUFFERED=1 \
    PATH=/opt/venv/bin:$PATH
EXPOSE 8766
CMD ["python", "server.py", "--host", "0.0.0.0", "--port", "8766"]
