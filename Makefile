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
#   make shots          screenshots of the page in .cache/shots/, rendered by
#                       WebKitGTK in podman on a virtual X server (no window
#                       on the desktop), from --dump output

APP_ID   := org.flatpark.Parkland
BIN      := dist/$(APP_ID)
IMAGE    ?= parkland-build
VERSION  ?= $(or $(shell git describe --tags --always --dirty 2>/dev/null),dev)
LDFLAGS  := -s -w -X main.version=$(VERSION)
MANIFEST := packaging/flatpak/$(APP_ID).yml

# While go.mod replaces github.com/flatpark/flatpark-spawn with
# ../flatpark-spawn (development before a flatpark-spawn release), the
# container gets that directory at the same relative place (/flatpark-spawn
# next to /work); without the replace nothing is mounted and the module
# comes from the module cache like any other. The host Go toolchain is
# static and mounted as is; the module cache is shared, the build cache is
# the container's own (cgo flags differ).
SPAWN    := $(abspath $(CURDIR)/../flatpark-spawn)
SPAWN_MOUNT := $(if $(shell grep -s '^replace github.com/flatpark/flatpark-spawn' go.mod),-v "$(SPAWN)":/flatpark-spawn:ro)
GOROOT   := $(shell $(GO) env GOROOT)
MODCACHE := $(shell $(GO) env GOMODCACHE)
PODMAN_RUN = podman run --rm --user "$$(id -u):$$(id -g)" \
	-v "$(CURDIR)":/work -w /work \
	$(SPAWN_MOUNT) \
	-v "$(GOROOT)":/opt/go:ro \
	-v "$(MODCACHE)":/go/pkg/mod \
	-v "$(CURDIR)/.cache/go-build":/go/cache \
	-e GOMODCACHE=/go/pkg/mod -e GOCACHE=/go/cache -e HOME=/tmp \
	$(IMAGE)

.PHONY: all build test lint gui gui-host image flatpak swap unswap shots clean

all: lint test build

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

gui: | .cache/go-build
	@podman image exists $(IMAGE) || $(MAKE) image
	$(PODMAN_RUN) go build -tags production -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) .

# The same build without podman, on a machine that has the GTK 4 and
# WebKitGTK 6 -dev packages (the release workflow, in Debian sid).
gui-host:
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

# The page with a stand-in for the Wails runtime that answers from --dump
# output (scripts/shots/runtime.js); this machine's apps are read, never
# changed. Icons come from the app directories, mounted read-only.
SHOTS_IMAGE ?= parkland-shots
SHOTS_APPS  := $(foreach d,$(wildcard $(HOME)/.local/share/flatpak/app /var/lib/flatpak/app),-v "$(d)":/apps$(d):ro)
shots: build
	@podman image exists $(SHOTS_IMAGE) || podman build -t $(SHOTS_IMAGE) -f scripts/shots/Containerfile scripts/shots
	GO=$(GO) scripts/shots/dumps.sh .cache/shots-data
	rm -rf .cache/shots
	timeout -s KILL 600 podman run --rm --user "$$(id -u):$$(id -g)" -e HOME=/tmp \
	    -e WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1 -e LIBGL_ALWAYS_SOFTWARE=1 \
	    -v "$(CURDIR)":/work:ro -v "$(CURDIR)/.cache":/cache $(SHOTS_APPS) $(SHOTS_IMAGE) \
	    /work/scripts/shots/run.sh /work/internal/gui/assets /cache/shots-data /cache/shots \
	    /work/scripts/shots/shots.json $(foreach d,$(wildcard $(HOME)/.local/share/flatpak/app /var/lib/flatpak/app),/apps$(d))

clean:
	$(GO) clean ./...
	rm -rf dist .cache
