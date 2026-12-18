# Wissensbasis-Dienst von skanu. Bauen aus dem Verzeichnis kb/.
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/kb ./cmd/kb
# Ein frisches Volume übernimmt den Besitzer dieses Verzeichnisses.
RUN mkdir /data

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/kb /kb
COPY --from=build --chown=65532:65532 /data /data
ENV KB_ADDR=:8081 KB_DATA=/data
USER 65532:65532
VOLUME /data
EXPOSE 8081
ENTRYPOINT ["/kb"]
