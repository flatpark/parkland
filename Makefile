GO    ?= go
GOFMT ?= gofmt

.PHONY: all build test lint clean

all: lint test build

# Pure Go, no cgo.
build:
	CGO_ENABLED=0 $(GO) build ./...

# Unit tests plus the comparisons with /usr/bin/flatpak in isolated
# installations; FPM_SKIP_HOST=1 (or -short) skips the read-only checks
# against this machine's real installations.
test:
	$(GO) vet ./...
	$(GO) test ./...

lint:
	$(GO) vet ./...
	@out="$$($(GOFMT) -l .)"; \
	if [ -n "$$out" ]; then echo "gofmt -l reports:"; echo "$$out"; exit 1; fi; echo "gofmt: ok"
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; else echo "staticcheck not installed, skipped"; fi

clean:
	$(GO) clean ./...
