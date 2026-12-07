# Parkland

**Parkland = Flatseal + Warehouse + FlatPark's own features**, in one
window, for every Flatpak app you have installed (from Flathub, FlatPark,
any other remote or a local bundle).

- **Permissions, like Flatseal.** Everything Flatseal lets you change,
  Parkland changes too, so you do not need Flatseal next to it.
- **Package management, like Warehouse.** See what is installed, how much
  room each app takes, what it left behind, and uninstall it.
- **FlatPark extras.** Suggested permissions of FlatPark apps as switches,
  and the flatpark-spawn panel.

![An app's permissions, with where each comes from](docs/preview/app.png)

## Permissions (Flatseal)

Pick an app on the left; its Permissions tab shows every permission with
where it comes from: the app itself, the system-wide or your own override.

- Shares, sockets, devices, features, filesystem access, persistent
  directories, environment variables, D-Bus names (session, system,
  accessibility) and USB devices.
- Portal permissions: background, notifications, microphone, speakers,
  camera and location.
- Every change is saved at once to your user override, written exactly as
  `flatpak override --user` would write it; "Restore defaults" removes the
  override. Changes take effect the next time the app starts.
- A global page edits the overrides that apply to all apps, and shows for
  each permission how many apps have it or are denied it.
- **Export**: the global page's Export tab writes a shell script that sets
  up the same apps and overrides on another machine: it writes the
  override files back as they are, adds the remotes and installs the apps
  (with rpak, which keeps rpak patches).
- **Advanced filter & edit**: find apps by any permission (network, home, a path
  such as `~/.ssh`, a bus name such as `org.freedesktop.Flatpak`, a
  variable), counting access through a wider one (`~/Downloads` through
  `home`), combined with the list's other filters, negated, all or any
  to match; the matching apps show as you change the conditions. Its
  batch column denies, allows or resets permissions in the chosen apps'
  own overrides at once, after a preview of what each app loses, and can
  be undone.

If something else changes an override while Parkland is open (Flatseal,
`flatpak override`, an editor), Parkland reloads instead of overwriting it.

## Package management (Warehouse)

- An app list with search and filters: remote, runtime, user or system
  installation, changed permissions, FlatPark suggestions, flatpark-spawn,
  warnings, apps `rpak patch` changed (with what it changed, on the About
  tab).
- **Disk** tab: the app's size, its data in `~/.var/app`, and the size of
  every directory it is allowed to reach; open its data directory in your
  file manager, clear its cache or delete its data.
- **About** tab: description, links, release notes, and whether its remote
  has a newer version.
- The global page lists the data apps left behind after they were
  uninstalled (and deletes it), and the installed runtimes with what keeps
  them (apps, SDKs, extension points, pins): the unused ones are those
  `flatpak uninstall --unused` would take, and can be uninstalled; any
  runtime can be pinned or unpinned.
- **Uninstall** an app, with or without its data.

![The Disk tab: how much room an app and its data take](docs/preview/disk.png)

### Management mode

Out of the box Parkland only reads and writes overrides; it cannot run
`flatpak` or anything else on your system. Uninstalling, deleting data,
uninstalling unused runtimes, pinning them and measuring directories Parkland cannot read
need that, so they are behind
**management mode**, which you turn on yourself: the uninstall dialog, a
Disk tab or Parkland's settings (the gear at the top of the list) add
`--talk-name=org.freedesktop.Flatpak` to Parkland's own override after you
confirm, and Parkland restarts so that it takes effect. With it on, Parkland
can run commands on your system; the settings turn it off again.

## FlatPark extras

- **Suggested permissions.** Many FlatPark apps work in a tight sandbox and
  offer extra permissions for optional features ("render with the host's
  Blender", "read aloud"). Parkland shows each one as a switch with its
  explanation; turning it on writes all the flags it needs at once, turning
  it off takes them away again.
- **flatpark-spawn panel.** For apps that use
  [flatpark-spawn](https://github.com/flatpark/flatpark-spawn) (running
  host tools such as compilers, `git` or language servers from inside the
  sandbox), choose how much of the host the app may use, edit the lists of
  commands, see which commands run on the host and why, and check the
  app's permission matches the level you chose.

These appear only for FlatPark apps and apps that use flatpark-spawn; every
other app gets the Flatseal and Warehouse parts.

## Install

From FlatPark:

```sh
flatpak install flatpark org.flatpark.Parkland
```

Open a given app's page directly (an open window switches to it):

```sh
flatpak run org.flatpark.Parkland --app <app-id>
```

Parkland is in English and Chinese and follows your system's language
unless its settings pick one (`FPM_LANG=en` or `FPM_LANG=zh` stands in for
the system's language). Its theme follows the system's, or the settings'.

## License

MIT, see [LICENSE](LICENSE).
