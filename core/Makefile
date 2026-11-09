VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/rualens/rualens/core/internal/version.Version=$(VERSION)

.PHONY: build test lint run

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/rualens ./cmd/rualens

test:
	go test -race ./...

lint:
	go vet ./...
	test -z "$$(gofmt -l .)"

run: build
	./bin/rualens all
