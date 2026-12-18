VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
DIST := server/internal/webui/dist
DEV_EMAIL ?= dev@example.com
DEV_HOST ?= localhost

.PHONY: all generate web server build test check dev-server dev-web docker clean

all: build

## generate: regenerate Go and TypeScript code from api/openapi.yaml
generate:
	cd server && go generate ./...
	cd web && pnpm gen:api

## web: build the SPA and copy it where the Go binary embeds it
web:
	cd web && FAMILYHUB_VERSION=$(VERSION) pnpm build
	find $(DIST) -mindepth 1 ! -name .gitkeep -delete
	cp -R web/build/. $(DIST)/

## server: build the binary with the current web build embedded
server:
	cd server && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ../bin/familyhub ./cmd/familyhub

build: web server

test:
	cd server && go test -race ./...
	cd web && pnpm test

check:
	cd server && go vet ./...
	cd web && pnpm check

## dev-server: API on :8080 with a fixed dev identity (no Cloudflare needed)
dev-server:
	cd server && FAMILYHUB_AUTH_MODE=dev FAMILYHUB_DEV_USER_EMAIL=$(DEV_EMAIL) \
		FAMILYHUB_DATA_DIR=../data FAMILYHUB_LOG_FORMAT=text go run ./cmd/familyhub

## dev-web: Vite dev server on :5173, proxying /api to dev-server (DEV_HOST=0.0.0.0 inside a container)
dev-web:
	cd web && pnpm dev --host $(DEV_HOST)

docker:
	docker build --build-arg VERSION=$(VERSION) -t familyhub:$(VERSION) .

clean:
	rm -rf bin web/build web/.svelte-kit
	find $(DIST) -mindepth 1 ! -name .gitkeep -delete
