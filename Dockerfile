FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    BITFAMINE_DB_PATH=/data/bitfamine.sqlite3

WORKDIR /app
COPY pyproject.toml README.md LICENSE ./
COPY src ./src
RUN pip install . \
    && useradd --system --uid 1000 --home-dir /app bitfamine \
    && mkdir /data && chown bitfamine /data

USER bitfamine
VOLUME /data
EXPOSE 8000

HEALTHCHECK --interval=30s --timeout=5s \
    CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/healthz')"

CMD ["bitfamine", "serve", "--host", "0.0.0.0", "--port", "8000"]
