VERSION ?= dev

.PHONY: all
all: quack quack-lsp

quack-lsp: $(wildcard cmd/quack-lsp/*.go internal/lspbridge/*.go) go.mod Makefile
	go build -trimpath -ldflags="-s -w" -o quack-lsp ./cmd/quack-lsp

quack: $(wildcard internal/lspbridge/*.go cmd/quack/*.go cmd/quack/*.h cmd/quack/*.c cmd/quack/*.m) cmd/quack/ssh.py go.mod go.sum Makefile \
		cmd/quack/share/applications/quack.desktop assets/icons/quack/icons.go assets/icons/quack/in-app/welcome.png $(wildcard assets/icons/quack/linux/hicolor/*/apps/quack.*)
	go build -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o quack ./cmd/quack

.PHONY: install-desktop test
install-desktop: quack
	./quack -install-desktop

test:
	go test -race ./...
	go vet ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" cmd/quack/testdata/scroll_x11.c $$(pkg-config --cflags --libs sdl2 gl xi xext x11); \
		"$$check"
endif
