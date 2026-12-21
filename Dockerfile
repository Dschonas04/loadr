FROM golang:1.27.5-trixie AS bau
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web ./web
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /loadr .

FROM debian:trixie-slim
ARG TARGETARCH
# Startversionen; yt-dlp erneuert sich danach selbst (LOADR_AKTUALISIEREN)
ARG YTDLP_VERSION=2026.12.06
ARG DENO_VERSION=v2.9.9
ARG BGUTIL_VERSION=2.0.2
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ffmpeg ca-certificates curl unzip; \
    case "${TARGETARCH:-amd64}" in \
      amd64) y=yt-dlp_linux; d=x86_64 ;; \
      arm64) y=yt-dlp_linux_aarch64; d=aarch64 ;; \
      *) echo "Architektur ${TARGETARCH} nicht unterstützt"; exit 1 ;; \
    esac; \
    mkdir -p /opt/yt-dlp /opt/yt-dlp-plugins /tmp/bau; cd /tmp/bau; \
    curl -fsSLO "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/${y}"; \
    curl -fsSLO "https://github.com/yt-dlp/yt-dlp/releases/download/${YTDLP_VERSION}/SHA2-256SUMS"; \
    grep " ${y}\$" SHA2-256SUMS | sha256sum -c -; \
    install -m 755 "${y}" /opt/yt-dlp/yt-dlp; \
    curl -fsSLO "https://github.com/denoland/deno/releases/download/${DENO_VERSION}/deno-${d}-unknown-linux-gnu.zip"; \
    curl -fsSLO "https://github.com/denoland/deno/releases/download/${DENO_VERSION}/deno-${d}-unknown-linux-gnu.zip.sha256sum"; \
    sha256sum -c "deno-${d}-unknown-linux-gnu.zip.sha256sum"; \
    unzip -q "deno-${d}-unknown-linux-gnu.zip" -d /usr/local/bin; \
    curl -fsSLo /opt/yt-dlp-plugins/bgutil-ytdlp-pot-provider.zip \
      "https://github.com/Brainicism/bgutil-ytdlp-pot-provider/releases/download/${BGUTIL_VERSION}/bgutil-ytdlp-pot-provider.zip"; \
    cd /; rm -rf /tmp/bau; \
    apt-get purge -y curl unzip; apt-get autoremove -y; rm -rf /var/lib/apt/lists/*; \
    useradd -u 1000 -m -d /home/loadr loadr; \
    mkdir -p /downloads /state; chown loadr:loadr /downloads /state /opt/yt-dlp /opt/yt-dlp/yt-dlp

COPY --from=bau /loadr /usr/local/bin/loadr
ENV LOADR_YTDLP=/opt/yt-dlp/yt-dlp \
    LOADR_ZIEL=/downloads \
    LOADR_STAND=/state
USER loadr
VOLUME ["/downloads", "/state"]
EXPOSE 8081
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s CMD ["/usr/local/bin/loadr", "gesund"]
ENTRYPOINT ["/usr/local/bin/loadr"]
