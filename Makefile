VERSION ?= dev

.PHONY: all
all: qe qe-lsp

qe-lsp: $(wildcard cmd/qe-lsp/*.go internal/lspbridge/*.go) go.mod Makefile
	go build -trimpath -ldflags="-s -w" -o qe-lsp ./cmd/qe-lsp

qe: $(wildcard internal/lspbridge/*.go cmd/qe/*.go cmd/qe/*.h cmd/qe/*.c cmd/qe/*.m) cmd/qe/ssh.py go.mod go.sum Makefile \
		cmd/qe/share/applications/qe.desktop $(wildcard cmd/qe/share/icons/hicolor/*/apps/qe.*)
	go build -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o qe ./cmd/qe

.PHONY: install-desktop test
install-desktop: qe
	./qe -install-desktop

test:
	go test -race ./...
	go vet ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" cmd/qe/testdata/scroll_x11.c $$(pkg-config --cflags --libs sdl2 gl xi xext x11); \
		"$$check"
endif
