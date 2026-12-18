qc: $(wildcard *.go) go.mod go.sum
	go build -trimpath -ldflags="-s -w" -o qc .

.PHONY: test
test:
	go test -race ./...
	go vet ./...
