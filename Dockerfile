# syntax=docker/dockerfile:1

# Web and Go stages run on the build machine's architecture and cross-compile,
# so multi-arch images build without emulation.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/pnpm-lock.yaml web/.npmrc ./
# Node 25+ no longer bundles corepack: install the pnpm version pinned in package.json.
RUN npm install -g "$(node -p 'require("./package.json").packageManager')"
RUN pnpm install --frozen-lockfile
COPY api /src/api
COPY web ./
ARG VERSION=dev
RUN FAMILYHUB_VERSION=$VERSION pnpm build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server ./
COPY --from=web /src/web/build ./internal/webui/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/familyhub ./cmd/familyhub \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/familyhub /familyhub
COPY --from=server --chown=65532:65532 /out/data /data
ENV FAMILYHUB_DATA_DIR=/data
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/familyhub", "healthcheck"]
ENTRYPOINT ["/familyhub"]
