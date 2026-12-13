VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@2025.1.1

.PHONY: build test lint install clean

build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o wrack ./cmd/wrack

test:
	go vet ./...
	go test -race ./...

lint:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go run $(STATICCHECK) ./...

install:
	go install -trimpath -ldflags "-s -w -X main.version=$(VERSION)" ./cmd/wrack

clean:
	rm -rf wrack dist
