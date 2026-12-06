// Command org.flatpark.Parkland is Parkland: a window over
// internal/core, or with --dump the same data as JSON on stdout.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/gui"
	"github.com/flatpark/parkland/internal/portal"
)

var version = "dev"

const usage = `Parkland (org.flatpark.Parkland) %s

Usage:
  org.flatpark.Parkland [--app <id>]         open the window (on <id>'s page;
                                            global or settings for those pages);
                                            a running window switches to it
  org.flatpark.Parkland --dump [--app <id>] [--no-disk]
                                            print what the window shows as JSON
                                            (the app list, or one app's page;
                                            --app global for the global page;
                                            a page's Disk tab is measured
                                            first unless --no-disk)
  org.flatpark.Parkland --version
`

func main() {
	fs := flag.NewFlagSet("org.flatpark.Parkland", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, version) }
	app := fs.String("app", "", "")
	dump := fs.Bool("dump", false, "")
	noDisk := fs.Bool("no-disk", false, "")
	showVersion := fs.Bool("version", false, "")
	// --restarted (not in the usage): started by Restart, so wait until
	// the old window has given up the single-instance name; else this
	// launch would only hand its --app to that window and exit.
	restarted := fs.Bool("restarted", false, "")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		os.Exit(2)
	}
	if fs.NArg() > 0 {
		fs.Usage()
		os.Exit(2)
	}
	switch {
	case *showVersion:
		fmt.Println(version)
	case *dump:
		if err := runDump(*app, !*noDisk); err != nil {
			fmt.Fprintln(os.Stderr, "org.flatpark.Parkland:", err)
			os.Exit(1)
		}
	default:
		warnNoDisplay(os.Stderr, os.Getenv)
		if *restarted {
			portal.WaitNameReleased(gui.AppID+".SingleInstance", 100, func() { time.Sleep(100 * time.Millisecond) })
		}
		if err := runGUI(*app); err != nil {
			fmt.Fprintln(os.Stderr, "org.flatpark.Parkland:", err)
			os.Exit(1)
		}
	}
}

// warnNoDisplay explains a start without a display before the window
// fails to open: a global override that denies the display sockets also
// takes them from Parkland (flatpak then sets neither variable). It only
// prints; the window is tried as usual so its own error still shows.
func warnNoDisplay(w io.Writer, getenv func(string) string) {
	if getenv("WAYLAND_DISPLAY") != "" || getenv("DISPLAY") != "" {
		return
	}
	fmt.Fprint(w, `org.flatpark.Parkland: neither WAYLAND_DISPLAY nor DISPLAY is set, so there is no display to open the window on.
If Parkland runs under Flatpak, a global override may deny the display sockets to every app. To fix it, either
clear your global override:
    flatpak override --user --reset
or give Parkland its display back:
    flatpak override --user --socket=wayland org.flatpark.Parkland
`)
}

// newParkland connects to the session's permission store (read only by
// --dump) and lists the apps.
func newParkland() (*core.Parkland, func()) {
	opts := core.Options{}
	store, err := portal.Connect("")
	if err != nil {
		opts.PortalError = err
		return core.New(opts), func() {}
	}
	opts.Portals = store
	return core.New(opts), func() { store.Close() }
}

func runDump(app string, disk bool) error {
	p, done := newParkland()
	defer done()
	d, err := p.MakeDumpWith(app, core.DumpOptions{Disk: disk})
	if err != nil {
		return err
	}
	return d.Write(os.Stdout)
}
