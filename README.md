# FlatPark 管家 / FlatPark Manager

`org.flatpark.Manager`: a Flatpak permission centre. It edits the
permissions of any installed app, from any remote, the way Flatseal does,
and adds FlatPark's grouped optional permissions and the flatpark-spawn
panel. See [DESIGN.md](DESIGN.md) for the plan.

This repository currently holds the core Go packages (step 1 of the design);
there is no GUI yet.

| Package | What it does |
|---|---|
| `internal/keyfile` | GLib key file reader/writer that keeps every line; edits behave like GKeyFile |
| `internal/ghash` | GLib `GHashTable` bucket order, so files come out in flatpak's order |
| `internal/installs` | finds installations (user, system, `installations.d`), lists apps (metadata, origin, name, icon, extensions), running instances |
| `internal/perms` | permission catalogue; manifest + overrides → effective permissions with provenance; user override writer; `flatpak override` flag parser |

The permission code is a port of flatpak's `FlatpakContext`
(`common/flatpak-context.c`, flatpak 1.18.6): overrides written here are
byte-identical to the ones `flatpak override` writes.

## Tests

```sh
make test   # go vet ./... && go test ./...
make lint   # go vet, gofmt, staticcheck if installed
make build  # CGO_ENABLED=0 go build ./...
```

Tests compare against the real `/usr/bin/flatpak` (not a wrapper on `PATH`)
running in throw-away installations: every directory it could touch points
into a temporary directory. Without `/usr/bin/flatpak` those tests are
skipped. A few tests also read (never write) this machine's real
installations and compare with `flatpak list` and `flatpak info`; skip them
with `FPM_SKIP_HOST=1` or `go test -short`.

## License

MIT, see [LICENSE](LICENSE).
