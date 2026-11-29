# FlatPark 管家 / FlatPark Manager

`org.flatpark.Manager`: a Flatpak permission centre. It edits the
permissions of any installed app, from any remote, the way Flatseal does,
and adds the flatpark-spawn panel (FlatPark's grouped optional permissions
come next). See [DESIGN.md](DESIGN.md) for the plan.

## Build and run

The window is Go + Wails v3 (GTK 4, WebKitGTK 6). It is built in a podman
container, so the host needs no GTK or WebKit development packages, and it
runs as a Flatpak on `org.gnome.Platform//51`.

```sh
make test      # core and service tests, no cgo (see Tests)
make gui       # dist/org.flatpark.Manager, built in podman (make image first
               # if the image is missing; make gui does it by itself)
make flatpak   # make gui, then package dist/ as the local Flatpak
               # org.flatpark.Manager and install it for this user (--reinstall)
make build     # dist/org.flatpark.Manager-nogui: no window, --dump works
```

Needs: Go 1.27, podman, `flatpak` with `org.flatpak.Builder` and
`org.gnome.Platform//51` + `org.gnome.Sdk//51` (Flathub), and
`../flatpark-spawn` next to this repository (`go.mod` replaces
`github.com/flatpark/flatpark-spawn` with it, for the `spawnconf` package;
the podman build mounts it read-only).

Start it:

```sh
flatpak run org.flatpark.Manager                 # the window
flatpak run org.flatpark.Manager --app <app-id>  # on that app's page; a
                                                 # running window switches to it
flatpak run org.flatpark.Manager --dump          # the app list as JSON, no window
flatpak run org.flatpark.Manager --dump --app <app-id>   # one app's page
flatpak run org.flatpark.Manager --dump --app global     # the global page
```

`--dump` prints what the window would show (in the sandbox, with the
sandbox's permissions), so it checks paths and permissions:
`.app.effective` is what `flatpak info --show-permissions <app-id>` prints.
The language follows the system (`LANG`, `LC_MESSAGES`, `LANGUAGE`);
`FPM_LANG=en` or `zh` overrides it.

## What is where

| Package | What it does |
|---|---|
| `internal/keyfile` | GLib key file reader/writer that keeps every line; edits behave like GKeyFile |
| `internal/ghash` | GLib `GHashTable` bucket order, so files come out in flatpak's order |
| `internal/installs` | finds installations (user, system, `installations.d`), lists apps (metadata, origin, name, icon, extensions), running instances |
| `internal/perms` | permission catalogue; manifest + overrides → effective permissions with provenance; user override writer; `flatpak override` flag parser |
| `internal/portal` | portal permissions in the permission store (Background, Notifications, Microphone, Speakers, Camera, Location) over D-Bus |
| `internal/core` | what the window shows and does, without the window: app list, pages, edits, global page, portals, flatpark-spawn panel, `--dump` |
| `internal/gui` | the service the page calls (thin over `core`) and the page itself (`assets/`: plain HTML, JS, CSS; no build step) |
| `gui_on.go` | Wails wiring (cgo; left out with `-tags nogui`) |

The permission code is a port of flatpak's `FlatpakContext`
(`common/flatpak-context.c`, flatpak 1.18.6): overrides written here are
byte-identical to the ones `flatpak override` writes. Every change in the
window is written to the user override at once (as Flatseal does); a page
that is out of date because a file changed on disk refuses the change and
reloads, and the window reloads when it regains focus.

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

## License

MIT, see [LICENSE](LICENSE).
