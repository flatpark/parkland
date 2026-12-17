# Parkland

**Parkland = Flatseal + Warehouse + FlatPark's own features**, in one
window, for every Flatpak app you have installed.

![An app's permissions, with where each comes from](docs/preview/app.png)

## Permissions (Flatseal)

- Everything Flatseal changes, plus portal permissions; each permission
  shows where it comes from (the app, the system, your override).
- Changes are saved at once to your user override, as
  `flatpak override --user` writes it.
- A global page for the overrides of all apps, an advanced filter with
  batch edits, and an export script that sets up the same apps and
  overrides on another machine.

## Package management (Warehouse)

- Search and filter the installed apps; see their size, data, release notes
  and available updates.
- Clean up what uninstalled apps left behind and unused runtimes; uninstall
  apps, with or without their data.

Uninstalling and deleting data run `flatpak` on your system, so they need
**management mode**, which you turn on yourself in the settings.

![The Disk tab: how much room an app and its data take](docs/preview/disk.png)

## FlatPark extras

- **Suggested permissions**: optional permissions of FlatPark apps as
  switches, each with what it is for.
- **flatpark-spawn**: a switch on every app that lets it run the host's
  toolchain (compilers, `git`, language servers, SDKs) directly from inside
  the sandbox, as if they were installed in it. Parkland deploys
  [flatpark-spawn](https://github.com/flatpark/flatpark-spawn) and turns it
  on or off with the app's override; nothing in the package is needed.

  An app with it on can run any command on your system as you. It is
  experimental: if an app misbehaves, switch it off to compare, and report
  problems to
  [flatpark-spawn](https://github.com/flatpark/flatpark-spawn/issues) rather
  than to the app's upstream.

## Install

```sh
flatpak install flatpark org.flatpark.Parkland
flatpak run org.flatpark.Parkland --app <app-id>   # open an app's page
```

Parkland's own texts follow the system's language unless the settings pick
one; app data (names, descriptions) follows it too. The page's source
language is English and translations live in
[`locales/`](locales/): a new
language is one file there (see [TRANSLATING.md](TRANSLATING.md)).

## License

MIT, see [LICENSE](LICENSE).
