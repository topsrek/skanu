# Hauptanwendung von skanu (Backend + Oberfläche).
# Bauen aus dem Repo-Wurzelverzeichnis: docker build -f app/Dockerfile .

FROM oven/bun:1 AS web
WORKDIR /src
COPY web/package.json web/bun.lock ./web/
RUN cd web && bun install --frozen-lockfile
COPY brand ./brand
COPY web ./web
# web/package.json ruft "node scripts/tokens.mjs" auf; in oven/bun gibt es kein node-Binary.
RUN command -v node >/dev/null || ln -s "$(command -v bun)" /usr/local/bin/node
RUN cd web && bun run build

FROM golang:1.27 AS go
WORKDIR /src
COPY app/go.mod app/go.sum ./
RUN go mod download
COPY app/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/skanu ./cmd/skanu
# Ein frisches Volume übernimmt den Besitzer dieses Verzeichnisses.
RUN mkdir /data

FROM gcr.io/distroless/static:nonroot
COPY --from=go /out/skanu /skanu
COPY --from=web /src/web/dist /web
COPY --from=go --chown=65532:65532 /data /data
ENV SKANU_ADDR=:8080 SKANU_DATA=/data SKANU_WEB_DIR=/web
USER 65532:65532
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/skanu"]
