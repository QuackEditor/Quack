VERSION ?= dev

qe: $(wildcard *.go *.h) qe.svg go.mod go.sum Makefile
	go build -trimpath -ldflags="-s -w -X main.appVersion=$(VERSION)" -o qe .

.PHONY: install-desktop test
install-desktop: qe
	./qe -install-desktop

test:
	go test -race ./...
	go vet ./...
