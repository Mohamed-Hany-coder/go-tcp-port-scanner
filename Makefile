.PHONY: build test test-race vet fmt clean

BINARY_NAME=tcpscan

build:
	go build -o bin/$(BINARY_NAME) ./cmd/tcpscan

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

clean:
	go clean ./...
	rm -rf bin/
