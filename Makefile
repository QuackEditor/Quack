qe: $(wildcard *.go *.h) qe.svg go.mod go.sum
	go build -trimpath -ldflags="-s -w" -o qe .

.PHONY: install-desktop test
install-desktop: qe
	./qe -install-desktop

test:
	go test -race ./...
	go vet ./...
