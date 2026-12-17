# Development toolchain: Go, Node, pnpm, make and gcc (for `go test -race`).
# Used by compose.dev.yml and .devcontainer; not the production image.
FROM node:26-bookworm-slim AS node

FROM golang:1.26-bookworm

COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /usr/local/lib/node_modules /usr/local/lib/node_modules
RUN ln -s ../lib/node_modules/npm/bin/npm-cli.js /usr/local/bin/npm \
 && ln -s ../lib/node_modules/npm/bin/npx-cli.js /usr/local/bin/npx

# Keep in step with "packageManager" in web/package.json.
ARG PNPM_VERSION=10.28.0
RUN npm install -g pnpm@${PNPM_VERSION}

# Files written to the mounted repo belong to this user; match it to yours (WSL default: 1000).
ARG DEV_UID=1000
ARG DEV_GID=1000
RUN groupadd --gid ${DEV_GID} dev \
 && useradd --uid ${DEV_UID} --gid ${DEV_GID} --create-home --shell /bin/bash dev \
 && mkdir -p /home/dev/go /home/dev/.cache/go-build /home/dev/.local/share/pnpm /workspace \
 && chown -R dev:dev /home/dev /workspace

USER dev
ENV GOPATH=/home/dev/go \
    GOCACHE=/home/dev/.cache/go-build \
    GOTOOLCHAIN=local \
    PNPM_HOME=/home/dev/.local/share/pnpm \
    PATH=/home/dev/go/bin:/home/dev/.local/share/pnpm:$PATH
RUN git config --global --add safe.directory /workspace \
 && pnpm config set store-dir /home/dev/.local/share/pnpm/store

WORKDIR /workspace
