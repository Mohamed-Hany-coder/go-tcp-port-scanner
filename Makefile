.PHONY: build test test-race cover vet fmt fmt-check clean

BINARY_NAME := tcpscan
CMD_PKG := ./cmd/tcpscan

build:
	go build -o bin/$(BINARY_NAME) $(CMD_PKG)

test:
	go test -v ./...

test-race:
	go test -race ./...

cover:
	go test -cover ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "Unformatted files:"; gofmt -l .; exit 1)

clean:
	go clean ./...
	rm -rf bin/
