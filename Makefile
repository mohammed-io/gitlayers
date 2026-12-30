.DEFAULT_GOAL := help

# One command from a fresh clone: tools from mise.toml, dependencies, the web
# UI, and the gitlayers binary.
setup:
	@command -v mise >/dev/null || (echo "mise not found: https://mise.jdx.dev/installing-mise.html" && exit 1)
	mise trust mise.toml
	mise install
	@# `mise env` puts the tools themselves on PATH, not the shims, which
	@# fail when a shell has no default version set.
	eval "$$(mise env -s bash)" && go mod download && $(MAKE) web-build install

build:
	go build -o gitlayers .

install:
	go install .

web-build:
	cd internal/server/web && npm ci && npm run build
	@touch internal/server/web/dist/.gitkeep # the build empties dist/

web-dev:
	cd internal/server/web && npm run dev

# Go backend with live reload (needs `air`: go install github.com/air-verse/air@latest).
# Usage: make go-watch REPO=/path/to/repo [ARGS="--addr 127.0.0.1:55599"]
go-watch:
	@command -v air >/dev/null || (echo "air not found: go install github.com/air-verse/air@latest" && exit 1)
	air -- $(ARGS) $(REPO)

# Rebuild the desktop app icon from its SVG (macOS; needs `brew install librsvg`).
icon:
	set=$$(mktemp -d)/appicon.iconset && mkdir -p $$set && \
	for size in 16 32 128 256 512; do \
		rsvg-convert -w $$size -h $$size assets/appicon.svg -o $$set/icon_$${size}x$${size}.png; \
		rsvg-convert -w $$((size * 2)) -h $$((size * 2)) assets/appicon.svg -o $$set/icon_$${size}x$${size}@2x.png; \
	done && \
	iconutil -c icns $$set -o assets/appicon.icns

test:
	GOCACHE=/private/tmp/gitlayers-gocache go test ./...

vet:
	GOCACHE=/private/tmp/gitlayers-gocache go vet ./...

clean:
	rm -f gitlayers

help:
	@echo "Usage: make <target>"
	@echo ""
	@echo "Targets:"
	@echo "  setup        Install tools (mise: Go, Node, air), dependencies, web UI and binary"
	@echo "  build        Build gitlayers binary"
	@echo "  install      go install both binaries into GOPATH/bin"
	@echo "  web-build    Install web deps and build the embedded SPA (web/dist)"
	@echo "  web-dev      Run the vite dev server with HMR on :55491 (proxies /api to :55492)"
	@echo "  go-watch     Rebuild/restart the Go server on .go changes (REPO=<repo> [ARGS=...])"
	@echo "  test         Run all tests"
	@echo "  vet          Run go vet"
	@echo "  icon         Rebuild assets/appicon.icns from assets/appicon.svg (macOS)"
	@echo "  clean        Remove built binary"
	@echo "  help         Show this help"
