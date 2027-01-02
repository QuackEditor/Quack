VERSION ?= $(or $(shell git rev-parse --short HEAD 2>/dev/null),dev)
VERSION := $(VERSION)

# Building quack restarts open windows, so build the helpers they start first.
.PHONY: all FORCE
all: quack-lsp quack-ext quack-term quack

# Relink after a commit even when no source file changed.
ifneq ($(shell ./quack -version 2>/dev/null),Quack $(VERSION))
quack: FORCE
endif

ifeq ($(shell uname -s),Linux)
# Exercise the remote server over the local SSH shim in the regular test run.
test: quack-lsp
test: export QUACK_TEST_SERVER ?= $(CURDIR)/quack-lsp

# Prefer the distribution SDL3. Ubuntu 24.04 and release builders can
# use a pinned shared library local to this checkout.
.PHONY: sdl3
sdl3: .sdl3/lib/libSDL3.so.0

.sdl3/lib/libSDL3.so.0: scripts/build-sdl3.sh scripts/sdl3-x11.patch
	sh $<

ifeq ($(shell pkg-config --exists sdl3 && echo yes),)
export PKG_CONFIG_PATH := $(CURDIR)/.sdl3/lib/pkgconfig:$(PKG_CONFIG_PATH)
quack test: .sdl3/lib/libSDL3.so.0
else
SDL3_TAG := sdl3pkgconfig
# Include nonstandard prefixes in both the runtime path and cgo's cache key.
ifneq ($(shell pkg-config --libs-only-L sdl3),)
quack test: export CGO_LDFLAGS := $(shell go env CGO_LDFLAGS) -Wl,-rpath,$(shell pkg-config --variable=libdir sdl3)
endif
endif
endif

shared_go := $(wildcard internal/remotehost/*.go internal/gitguard/*.go internal/toolpath/*.go internal/localfile/*.go internal/lspbridge/*.go internal/markup/*.go internal/extbridge/*.go internal/webframe/*.go internal/registry/*.go)

quack-lsp: $(shared_go) $(wildcard internal/lsphover/*.go cmd/quack-lsp/*.go cmd/quack-lsp/*.js internal/markdown/*.go) go.mod Makefile
	go build -trimpath -ldflags="-s -w" -o quack-lsp ./cmd/quack-lsp

quack-ext: $(shared_go) $(wildcard cmd/quack-ext/*.go cmd/quack-ext/*.js internal/httpbridge/*.go internal/httpbridge/https/*.go internal/markdown/*.go extensions/sdk/*) $(shell find extensions/sdk/template -type f) go.mod go.sum Makefile
	go build -tags=quack -trimpath -ldflags="-s -w" -o quack-ext ./cmd/quack-ext

quack-term: $(wildcard cmd/quack-term/*.go internal/termbridge/*.go) go.mod go.sum Makefile
	go build -trimpath -ldflags="-s -w" -o quack-term ./cmd/quack-term

quack: $(shared_go) $(wildcard internal/termbridge/*.go) $(wildcard internal/httpbridge/*.go cmd/quack/*.go cmd/quack/*.h cmd/quack/*.c cmd/quack/*.m) cmd/quack/ssh.py cmd/quack/tips.txt go.mod go.sum Makefile \
		cmd/quack/share/applications/quack.desktop assets/icons/quack/icons.go assets/icons/quack/in-app/welcome.png $(wildcard assets/icons/quack/linux/hicolor/*/apps/quack.*)
	go build $(if $(SDL3_TAG),-tags=$(SDL3_TAG)) -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o quack ./cmd/quack
	-@./quack -restart

.PHONY: install-desktop test types
install-desktop: quack
	./quack -install-desktop

# Check the types of extensions with TypeScript. This needs bun.
types:
	cd extensions && bun install --frozen-lockfile && bun run types

# Split cmd/quack's tests between processes. Go cannot tell which files those
# read, so do not cache the result. An empty value uses one process.
QUACK_TEST_JOBS ?= auto

test:
	QUACK_TEST_JOBS=$(QUACK_TEST_JOBS) go test -tags="quack $(SDL3_TAG)" -race -count=1 ./...
	go vet -tags="quack $(SDL3_TAG)" ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" cmd/quack/testdata/compiler_linux.c; \
		"$$check"; \
		$(CC) -o "$$check" cmd/quack/testdata/scroll_x11.c -Wl,-rpath,"$$(pkg-config --variable=libdir sdl3)" \
			$$(pkg-config --cflags --libs sdl3 gl xi xext x11); \
		"$$check"
endif
