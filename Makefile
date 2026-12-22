VERSION ?= dev

.PHONY: all
all: quack quack-lsp

ifeq ($(shell uname -s),Linux)
# Use the distribution SDL3 when available. Ubuntu 24.04 and release
# builders can use a pinned, statically linked copy local to this checkout.
.PHONY: sdl3
sdl3: .sdl3/lib/pkgconfig/sdl3.pc

.sdl3/lib/pkgconfig/sdl3.pc: scripts/build-sdl3.sh
	sh $<

ifeq ($(shell pkg-config --exists sdl3 && echo yes),)
export PKG_CONFIG_PATH := $(CURDIR)/.sdl3/lib/pkgconfig:$(PKG_CONFIG_PATH)
quack test: .sdl3/lib/pkgconfig/sdl3.pc
else
SDL3_FLAGS := -tags=sdl3pkgconfig
endif
endif

quack-lsp: $(wildcard cmd/quack-lsp/*.go internal/lspbridge/*.go) go.mod Makefile
	go build -trimpath -ldflags="-s -w" -o quack-lsp ./cmd/quack-lsp

quack: $(wildcard internal/lspbridge/*.go cmd/quack/*.go cmd/quack/*.h cmd/quack/*.c cmd/quack/*.m) cmd/quack/ssh.py go.mod go.sum Makefile \
		cmd/quack/share/applications/quack.desktop assets/icons/quack/icons.go assets/icons/quack/in-app/welcome.png $(wildcard assets/icons/quack/linux/hicolor/*/apps/quack.*)
	go build $(SDL3_FLAGS) -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o quack ./cmd/quack

.PHONY: install-desktop test
install-desktop: quack
	./quack -install-desktop

test:
	go test $(SDL3_FLAGS) -race ./...
	go vet $(SDL3_FLAGS) ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" cmd/quack/testdata/scroll_x11.c $$(pkg-config --cflags --libs sdl3 gl xi xext x11); \
		"$$check"
endif
