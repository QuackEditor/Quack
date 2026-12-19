VERSION ?= dev

qe: $(wildcard *.go *.h) qe.svg go.mod go.sum Makefile
	go build -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o qe .

.PHONY: install-desktop test
install-desktop: qe
	./qe -install-desktop

test:
	go test -race ./...
	go vet ./...
ifeq ($(shell uname -s),Linux)
	@set -e; check=$$(mktemp); trap 'rm -f "$$check"' EXIT; \
		$(CC) -o "$$check" testdata/scroll_x11.c $$(pkg-config --cflags --libs sdl2 xi xext x11); \
		"$$check"
endif
