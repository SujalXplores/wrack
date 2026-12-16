VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@2025.1.1
NPM_VERSION ?= $(patsubst v%,%,$(VERSION))
NPM_DIR := dist/npm
NPM_TARGETS := darwin/amd64 darwin/arm64 linux/amd64 linux/arm64

.PHONY: build test lint install npm clean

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

npm:
	rm -rf $(NPM_DIR)
	mkdir -p $(NPM_DIR)/vendor
	cp -R npm/. $(NPM_DIR)/
	cp README.md LICENSE $(NPM_DIR)/
	for t in $(NPM_TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w -X main.version=$(NPM_VERSION)" -o $(NPM_DIR)/vendor/wrack-$$os-$$arch ./cmd/wrack || exit 1; \
	done
	cd $(NPM_DIR) && npm version --no-git-tag-version --allow-same-version $(NPM_VERSION) >/dev/null

clean:
	rm -rf wrack dist
