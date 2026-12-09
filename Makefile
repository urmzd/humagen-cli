.PHONY: check fmt fmt-check vet test build install

check: fmt-check vet test build

fmt:
	gofmt -w agent cmd examples internal

fmt-check:
	@unformatted=$$(gofmt -l agent cmd examples internal) && \
	  { test -z "$$unformatted" || { printf '%s\n' "$$unformatted"; exit 1; }; }

vet:
	go vet ./...

test:
	go test -race ./...

build:
	mkdir -p bin
	go build -o bin/ ./cmd/humagen ./cmd/humagen-mcp

install:
	go install ./cmd/humagen ./cmd/humagen-mcp
