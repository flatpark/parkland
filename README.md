# FlatPark 管家 / FlatPark Manager

`org.flatpark.Manager`: a Flatpak permission centre. It edits the
permissions of any installed app, from any remote, the way Flatseal does,
and adds FlatPark's suggested permissions (`flatpark::option::*` in an
app's metainfo) as switches and the flatpark-spawn panel. Each app has a
Permissions, a Disk (sizes, data in `~/.var/app`, the directories it can
reach) and an About tab (description, links, releases, newer versions on
its remote); the global page lists left-over data and runtimes. Apps can
be uninstalled once the management profile is on (see below). See [DESIGN.md](DESIGN.md) for the plan.

## Install

From FlatPark (once it is listed; the package is drafted in
`packaging/flatpark/org.flatpark.Manager/`):

```sh
flatpak install flatpark org.flatpark.Manager
```

Or a local build of this checkout, installed for your user (see Build):

```sh
make flatpak
```

Start it:

```sh
flatpak run org.flatpark.Manager                 # the window
flatpak run org.flatpark.Manager --app <app-id>  # on that app's page; a
                                                 # running window switches to it
flatpak run org.flatpark.Manager --dump          # the app list as JSON, no window
flatpak run org.flatpark.Manager --dump --app <app-id>   # one app's page
flatpak run org.flatpark.Manager --dump --app global     # the global page
flatpak run org.flatpark.Manager --dump --app <app-id> --no-disk  # without
                                                 # measuring the Disk tab
```

With `--app`, the page's Disk tab is measured before printing (`.disk`;
sizes count each inode once, like `du -sb`).

**Management profile.** Uninstalling runs `flatpak-spawn --host flatpak
uninstall …`, which needs `--talk-name=org.freedesktop.Flatpak`. The
manager does not ship with it: the uninstall dialog (or the ⋯ menu) turns
the profile on by writing that talk-name into the manager's own user
override, and it takes effect when the manager restarts; the ⋯ menu turns
it off again (the entry is deleted). With it on, the manager can run
commands on the host.

`--dump` prints what the window would show (in the sandbox, with the
sandbox's permissions), so it checks paths and permissions:
`.app.effective` is what `flatpak info --show-permissions <app-id>` prints.
The language follows the system (`LANG`, `LC_MESSAGES`, `LANGUAGE`);
`FPM_LANG=en` or `zh` overrides it.

## Build

The window is Go + Wails v3 (GTK 4, WebKitGTK 6). It is built in a podman
container, so the host needs no GTK or WebKit development packages, and it
runs as a Flatpak on `org.gnome.Platform//51`.

```sh
make test      # core and service tests, no cgo (see Tests)
make gui       # dist/org.flatpark.Manager, built in podman (make image first
               # if the image is missing; make gui does it by itself)
make gui-host  # the same build without podman, on a machine that has the
               # GTK 4 / WebKitGTK 6 -dev packages (what the release workflow runs)
make flatpak   # make gui, then package dist/ as the local Flatpak
               # org.flatpark.Manager and install it for this user (--reinstall)
make build     # dist/org.flatpark.Manager-nogui: no window, --dump works
make shots     # screenshots of the page in .cache/shots/ (see Tests)
```

Needs: Go 1.27, podman, `flatpak` with `org.flatpak.Builder` and
`org.gnome.Platform//51` + `org.gnome.Sdk//51` (Flathub). While `go.mod`
replaces `github.com/flatpark/flatpark-spawn` with `../flatpark-spawn`
(development ahead of a flatpark-spawn release, for the `spawnconf`
package), that checkout must sit next to this one; the podman build then
mounts it read-only. Without the replace, the module is fetched like any
other and nothing else changes.

## What is where

| Package | What it does |
|---|---|
| `internal/keyfile` | GLib key file reader/writer that keeps every line; edits behave like GKeyFile |
| `internal/ghash` | GLib `GHashTable` bucket order, so files come out in flatpak's order |
| `internal/installs` | finds installations (user, system, `installations.d`), lists apps (metadata, origin, name, icon, extensions), running instances |
| `internal/perms` | permission catalogue; manifest + overrides → effective permissions with provenance; user override writer; `flatpak override` flag parser |
| `internal/appinfo` | AppStream metainfo (description, links, releases), FlatPark's `flatpark::` keys, remotes' catalogues streamed and indexed, AppStream vercmp |
| `internal/diskuse` | directory sizes as `du -sb` counts them (inode dedup, cancellable, background runner with a session cache), where filesystem permissions point, left-over data, runtimes |
| `internal/portal` | portal permissions in the permission store (Background, Notifications, Microphone, Speakers, Camera, Location) over D-Bus; OpenURI's OpenDirectory |
| `internal/core` | what the window shows and does, without the window: app list, pages, edits, global page, portals, flatpark-spawn panel, `--dump` |
| `internal/gui` | the service the page calls (thin over `core`) and the page itself (`assets/`: plain HTML, JS, CSS; no build step) |
| `gui_on.go` | Wails wiring (cgo; left out with `-tags nogui`) |

The permission code is a port of flatpak's `FlatpakContext`
(`common/flatpak-context.c`, flatpak 1.18.6): overrides written here are
byte-identical to the ones `flatpak override` writes. Every change in the
window is written to the user override at once (as Flatseal does); a page
that is out of date because a file changed on disk refuses the change and
reloads, and the window reloads when it regains focus.

The flatpark-spawn panel writes `config.yaml` through `spawnconf.Edit`
(comments and layout kept, refused when the file changed since the page
read it). A change of an app's level also brings its
`org.freedesktop.Flatpak` talk-name in line, in the same click, by the rule
of `flatpark-spawn set`: level off takes it away, a level of the app's own
grants it (after asking: that step leaves the sandbox), following the
global settings leaves it alone.

## Tests

```sh
make test   # go vet + go test, -tags nogui, CGO_ENABLED=0
make lint   # go vet, gofmt, staticcheck if installed
```

- Comparisons with the real `/usr/bin/flatpak` (not a wrapper on `PATH`)
  in throw-away installations: every directory it could touch points into
  a temporary directory. After each edit the core tests compare the page
  with `flatpak info --show-permissions`. Without `/usr/bin/flatpak` those
  tests are skipped.
- Portal tests run their own `dbus-daemon` with a configuration that has
  no service directories (nothing can be activated, so the session's real
  permission store is never started or reached), against a fake store and
  against the system's `xdg-permission-store` with its database in a
  temporary directory.
- A few tests read (never write) this machine's real installations and
  compare with `flatpak list` and `flatpak info`; skip them with
  `FPM_SKIP_HOST=1` or `go test -short`.
- `scripts/smoke-page.mjs` renders every page of the window with a stubbed
  DOM from `--dump` output (`node`; see its header), to catch errors in the
  page's code without opening a window.
- `make shots` renders the real page in WebKitGTK 6 on a virtual X server
  in podman (image `manager-shots`, `scripts/shots/`), answering the page's
  calls from `--dump` output: this machine's apps, read through the nogui
  binary (nothing is written), and the isolated fixture of the core tests,
  which has a flatpark-spawn panel. The shots are listed in
  `scripts/shots/shots.json`; no window opens on the desktop.

## Release

Pushing a tag `vX.Y.Z` runs `.github/workflows/release.yml`: `build.yml`
tests, builds the window for x86_64 and aarch64 in Debian sid (so it links
nothing newer than `org.gnome.Platform//51` has) and the release job
publishes `org.flatpark.Manager-x86_64`, `org.flatpark.Manager-aarch64` and
`SHA256SUMS` as a GitHub Release, then tells FlatPark
(`flatpark/publish-action`), whose update job pins the new binaries in
`registry/org.flatpark.Manager`. Every push and pull request runs
`build.yml` alone (`make lint test`, and both builds).

1. Before the first release that needs a new flatpark-spawn: tag
   flatpark-spawn, then in `go.mod` drop the `replace` line, require that
   tag (`go get github.com/flatpark/flatpark-spawn@vX.Y.Z`, `go mod tidy`)
   and commit. The Makefile and the workflows need no change: they look for
   the `replace` line and only then use `../flatpark-spawn`.
2. `make test` and `make flatpak` pass; try the window.
3. `git tag vX.Y.Z && git push origin vX.Y.Z`.
4. First release only: copy `packaging/flatpark/org.flatpark.Manager/` to
   flatpark/flatpark as `registry/org.flatpark.Manager/`, with its row in
   `docs/reference/upstream-approvals.md`, the real screenshots, and the
   version, URLs, sha256 and size of the release in place of the
   placeholders (marked `PLACEHOLDER`, and the zero sha256s).

## License

MIT, see [LICENSE](LICENSE).
