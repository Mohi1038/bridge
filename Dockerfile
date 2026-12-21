FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /src
COPY core/go.mod core/go.sum ./core/
WORKDIR /src/core
RUN go mod download

COPY core/ ./
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/bridge ./cmd/bridge

FROM alpine:3.25
LABEL org.opencontainers.image.source="https://github.com/Mohi1038/bridge"
LABEL org.opencontainers.image.description="Bridge headless local-first TLS 1.3 file & device connectivity node"
LABEL org.opencontainers.image.licenses="MIT"

RUN adduser -D -u 10001 bridge && mkdir -p /data /downloads && chown -R bridge:bridge /data /downloads
COPY --from=builder /out/bridge /usr/local/bin/bridge

USER bridge
EXPOSE 53317
VOLUME ["/data", "/downloads"]

ENTRYPOINT ["bridge", "--data-dir=/data", "--download-dir=/downloads", "--listen=:53317"]
