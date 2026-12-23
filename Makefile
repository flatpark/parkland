GO    ?= go
GOFMT ?= gofmt

# Two builds:
#   make test / build   the core and everything but the window: pure Go, no
#                       cgo, on the host (-tags nogui leaves out the Wails part)
#   make gui            the window, in a podman container that holds the GTK 4
#                       and WebKitGTK 6 -dev packages, so the host needs none
#   make flatpak        dist/ packaged as the local Flatpak org.flatpark.Parkland
#                       and installed for this user (--reinstall)
#   make swap           make gui, then the installed (user) Parkland's binary
#                       replaced by dist/'s in place; make unswap puts it back
#   make payload        the gate payload the window carries
#                       (internal/gatepayload/pin.mk), fetched and checked;
#                       make gui and gui-host do it first

APP_ID   := org.flatpark.Parkland
BIN      := dist/$(APP_ID)
IMAGE    ?= parkland-build
VERSION  ?= $(or $(shell git describe --tags --always --dirty 2>/dev/null),dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
MANIFEST := packaging/flatpak/$(APP_ID).yml

# While go.mod replaces github.com/flatpark/gate with
# ../gate, or a go.work (not committed) uses it (development
# before a gate release), the container gets that directory at
# the same relative place (/gate next to /work); without either
# nothing is mounted and the module comes from the module cache like any
# other. The host Go toolchain is
# static and mounted as is; the module cache is shared, the build cache is
# the container's own (cgo flags differ).
GATE    := $(abspath $(CURDIR)/../gate)
GATE_MOUNT := $(if $(shell grep -s '^replace github.com/flatpark/gate' go.mod; grep -s 'gate' go.work),-v "$(GATE)":/gate:ro)
GOROOT   := $(shell $(GO) env GOROOT)
MODCACHE := $(shell $(GO) env GOMODCACHE)
PODMAN_RUN = podman run --rm --user "$$(id -u):$$(id -g)" \
	-v "$(CURDIR)":/work -w /work \
	$(GATE_MOUNT) \
	-v "$(GOROOT)":/opt/go:ro \
	-v "$(MODCACHE)":/go/pkg/mod \
	-v "$(CURDIR)/.cache/go-build":/go/cache \
	-e GOMODCACHE=/go/pkg/mod -e GOCACHE=/go/cache -e HOME=/tmp \
	$(IMAGE)

.PHONY: all build test lint gui gui-host image flatpak swap unswap clean payload

all: lint test build

# The gate payload (internal/gatepayload): the pinned release
# tarball of this machine's architecture, checked against pin.mk's sha256,
# or GATE_PAYLOAD=<a local tarball> (development:
# ../gate/.build/dist/gate-<version>-<arch>.tar.gz).
# go:embed carries data/gate.tar.gz; make build and make test do
# without it (Parkland then says it carries no payload).
include internal/gatepayload/pin.mk
ARCH          ?= $(shell uname -m)
GATE_PAYLOAD ?=
PAYLOAD       := internal/gatepayload/data/gate.tar.gz
PAYLOAD_SHA   := $(GATE_SHA256_$(ARCH))
PAYLOAD_URL   := https://github.com/flatpark/gate/releases/download/v$(GATE_VERSION)/gate-$(GATE_VERSION)-$(ARCH).tar.gz
payload:
	@set -e; if [ -n "$(GATE_PAYLOAD)" ]; then \
		install -m644 "$(GATE_PAYLOAD)" $(PAYLOAD); \
		echo "payload: $(GATE_PAYLOAD) (local, $$(tar xzOf $(PAYLOAD) VERSION))"; exit 0; fi; \
	if [ -z "$(PAYLOAD_SHA)" ]; then echo "payload: pin.mk has no sha256 for $(ARCH)" >&2; exit 1; fi; \
	if [ -f $(PAYLOAD) ] && echo "$(PAYLOAD_SHA)  $(PAYLOAD)" | sha256sum -c --status; then \
		echo "payload: gate $(GATE_VERSION) $(ARCH) (already there)"; exit 0; fi; \
	curl -fsSL -o $(PAYLOAD).tmp "$(PAYLOAD_URL)"; \
	echo "$(PAYLOAD_SHA)  $(PAYLOAD).tmp" | sha256sum -c --status || { rm -f $(PAYLOAD).tmp; echo "payload: sha256 mismatch: $(PAYLOAD_URL)" >&2; exit 1; }; \
	mv -f $(PAYLOAD).tmp $(PAYLOAD); echo "payload: gate $(GATE_VERSION) $(ARCH)"

# The command without the window (--dump works, the window does not).
build:
	CGO_ENABLED=0 $(GO) build -tags nogui ./...
	CGO_ENABLED=0 $(GO) build -tags nogui -trimpath -ldflags="$(LDFLAGS)" -o dist/$(APP_ID)-nogui .

# Unit tests, the comparisons with /usr/bin/flatpak in isolated
# installations and the portal tests on a private dbus-daemon; no cgo.
# FPM_SKIP_HOST=1 (or -short) skips the read-only checks against this
# machine's real installations.
test:
	CGO_ENABLED=0 $(GO) vet -tags nogui ./...
	CGO_ENABLED=0 $(GO) test -tags nogui ./...

lint:
	CGO_ENABLED=0 $(GO) vet -tags nogui ./...
	@out="$$($(GOFMT) -l .)"; \
	if [ -n "$$out" ]; then echo "gofmt -l reports:"; echo "$$out"; exit 1; fi; echo "gofmt: ok"
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck -tags nogui ./...; else echo "staticcheck not installed, skipped"; fi

image:
	podman build -t $(IMAGE) -f scripts/Containerfile scripts

gui: payload | .cache/go-build
	@podman image exists $(IMAGE) || $(MAKE) image
	$(PODMAN_RUN) go build -tags production -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) .

# The same build without podman, on a machine that has the GTK 4 and
# WebKitGTK 6 -dev packages (the release workflow, in Debian sid).
gui-host: payload
	$(GO) build -tags production -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) .

.cache/go-build:
	mkdir -p $@

# Local test build of the Flatpak: packages $(BIN) as built by make gui (the
# release build compiles in the GNOME SDK instead).
flatpak: gui
	flatpak run org.flatpak.Builder --force-clean --disable-rofiles-fuse --repo=.cache/repo .cache/flatpak-build $(MANIFEST)
	flatpak build-bundle --runtime-repo=https://dl.flathub.org/repo/flathub.flatpakrepo .cache/repo .cache/$(APP_ID).flatpak $(APP_ID)
	flatpak install --user -y --noninteractive --reinstall --bundle .cache/$(APP_ID).flatpak

# Quick look at a change in the installed app (user installation, from any
# remote): the binary is extra-data (files/extra/, written by apply_extra,
# not hard links into the ostree repo), so it can be replaced in place,
# copied next to it and renamed over it. The first swap keeps the installed
# one as .orig; unswap restores it. The next flatpak update or reinstall
# puts the released binary back anyway.
EXTRA = $$(flatpak info --user --show-location $(APP_ID))/files/extra
swap: gui
	@d="$(EXTRA)"; test -f "$$d/$(APP_ID)" || { echo "$(APP_ID) is not installed for this user"; exit 1; }; \
	if flatpak ps --columns=application | grep -qx '$(APP_ID)'; then echo "$(APP_ID) is running: close it first"; exit 1; fi; \
	[ -e "$$d/$(APP_ID).orig" ] || cp -a "$$d/$(APP_ID)" "$$d/$(APP_ID).orig"; \
	install -m755 $(BIN) "$$d/.$(APP_ID).new" && mv -f "$$d/.$(APP_ID).new" "$$d/$(APP_ID)" && \
	echo "swapped: $$d/$(APP_ID) ($(VERSION))"

unswap:
	@d="$(EXTRA)"; test -f "$$d/$(APP_ID).orig" || { echo "nothing to restore"; exit 1; }; \
	mv -f "$$d/$(APP_ID).orig" "$$d/$(APP_ID)" && echo "restored: $$d/$(APP_ID)"

clean:
	$(GO) clean ./...
	rm -rf dist .cache
