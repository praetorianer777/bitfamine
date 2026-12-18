FROM node:26-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ ./
RUN npm run build

FROM golang:1.26-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/frontend/dist/app ./frontend/dist/app
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/bitfamine ./cmd/bitfamine \
    && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12
COPY --from=backend /out/bitfamine /usr/local/bin/bitfamine
# uid 1000 matches the usual owner of a bind-mounted ./data directory.
COPY --from=backend --chown=1000:1000 /out/data /data
USER 1000:1000
ENV BITFAMINE_DB_PATH=/data/bitfamine.sqlite3
VOLUME /data
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s CMD ["/usr/local/bin/bitfamine", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/bitfamine"]
CMD ["serve", "--host", "0.0.0.0", "--port", "8000"]
