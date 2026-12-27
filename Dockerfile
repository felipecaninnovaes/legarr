# syntax=docker/dockerfile:1
# legarr image: frontend and Go binary built natively on the build platform
# (cross-compiled, no emulation), final stage on Alpine with ffmpeg.
# Decisions: docs/adr/0006-docker-image-distribution.md

FROM --platform=$BUILDPLATFORM node:26-alpine AS web
RUN npm install --global pnpm@11.25.0
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/legarr ./cmd/legarr

FROM alpine:3.25
# /config stays owned by root: the entrypoint hands it to PUID:PGID.
RUN apk add --no-cache ffmpeg tzdata su-exec \
    && addgroup -g 1000 legarr \
    && adduser -D -H -u 1000 -G legarr -s /sbin/nologin legarr \
    && mkdir /config
COPY --from=build /out/legarr /usr/local/bin/legarr
COPY --chmod=0755 docker/entrypoint.sh /usr/local/bin/entrypoint.sh

LABEL org.opencontainers.image.title="legarr" \
      org.opencontainers.image.description="Translates existing subtitles to pt-BR for Sonarr and Radarr" \
      org.opencontainers.image.source="https://github.com/felipecaninnovaes/legarr" \
      org.opencontainers.image.licenses="MIT"

ENV LEGARR_CONFIG_DIR=/config
VOLUME /config
EXPOSE 6868
HEALTHCHECK --interval=30s --timeout=10s --start-period=30s --start-interval=2s --retries=3 \
    CMD ["legarr", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
