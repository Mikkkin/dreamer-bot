# syntax=docker/dockerfile:1
#
# Multi-arch image (linux/amd64, linux/arm64). Both build stages run on the
# build host's native platform: the Mini App bundle is architecture-neutral
# and Go cross-compiles, so no QEMU emulation is needed.
#
# Base images are written out literally (tag@index-digest) in the FROM lines,
# not through ARGs: Dependabot only parses literal image references, so this
# is what keeps them updated. Keep the golang tag in step with the toolchain
# line in go.mod (CI's setup-go and govulncheck use that one).

# ---- Mini App (React + Vite) ------------------------------------------------
FROM --platform=$BUILDPLATFORM oven/bun:1.4.4-alpine@sha256:4cf82f5686b196504fe119db3fcd9185b191f82ece82c40680e597228ec6070a AS web
WORKDIR /web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

# ---- Go binary --------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.27.2-alpine@sha256:f92b6ef800e499660581efdabdf25d9d817a9d124eaf900924f0504e7e27e12d AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=web /web/dist ./internal/webapp/dist
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -ldflags="-s -w -buildid= -X main.version=${VERSION}" -o /out/dreamer ./cmd/dreamer \
 && mkdir -p /out/data

# ---- Runtime: no shell, no package manager, non-root ------------------------
FROM gcr.io/distroless/static-debian13:nonroot@sha256:e2e927ec666bae08560abb3c55d0659eceabb657f56b6782ab500a9fc7f555e3
LABEL org.opencontainers.image.title="dreamer-bot" \
      org.opencontainers.image.description="Private Telegram wishlist and recipes bot with a Mini App" \
      org.opencontainers.image.source="https://github.com/Mikkkin/dreamer-bot"
COPY --from=build /out/dreamer /app/dreamer
# A named volume mounted here inherits this ownership on first use.
COPY --from=build --chown=65532:65532 /out/data /data
ENV DATA_DIR=/data HTTP_ADDR=:8080
USER 65532:65532
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/app/dreamer", "healthcheck"]
ENTRYPOINT ["/app/dreamer"]
