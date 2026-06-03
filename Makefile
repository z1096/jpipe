GO       := go
BIN_DIR  := bin
LDFLAGS  := -ldflags "-X main.Version=$(shell git describe --tags --always 2>/dev/null || echo dev) -X main.Date=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)"

.PHONY: all build build_jpipe build_fakejs test test_unit test_integration lint clean smoke

all: build

build: build_jpipe build_fakejs

build_jpipe: | $(BIN_DIR)
	$(GO) build $(LDFLAGS) -o $(BIN_DIR)/jpipe ./cmd/jpipe

build_fakejs: | $(BIN_DIR)
	$(GO) build -o $(BIN_DIR)/fakejs ./cmd/fakejs

test: test_unit test_integration

test_unit:
	$(GO) test -race -count=1 ./internal/...

test_integration: build_fakejs
	$(GO) test -race -count=1 -tags=integration ./cmd/jpipe/...

lint:
	$(GO) vet ./...
	gofmt -l . | tee /dev/stderr | (! read)

clean:
	rm -rf $(BIN_DIR) coverage.out coverage.html

smoke: build_jpipe
	./scripts/smoke.sh

$(BIN_DIR):
	mkdir -p $(BIN_DIR)
