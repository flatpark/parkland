// Command org.flatpark.Manager is the FlatPark manager: a window over
// internal/core, or with --dump the same data as JSON on stdout.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/flatpark/manager/internal/core"
	"github.com/flatpark/manager/internal/portal"
)

var version = "dev"

const usage = `FlatPark Manager (org.flatpark.Manager) %s

Usage:
  org.flatpark.Manager [--app <id>]         open the window (on <id>'s page);
                                            a running window switches to it
  org.flatpark.Manager --dump [--app <id>] [--no-disk]
                                            print what the window shows as JSON
                                            (the app list, or one app's page;
                                            --app global for the global page;
                                            a page's Disk tab is measured
                                            first unless --no-disk)
  org.flatpark.Manager --version
`

func main() {
	fs := flag.NewFlagSet("org.flatpark.Manager", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprintf(os.Stderr, usage, version) }
	app := fs.String("app", "", "")
	dump := fs.Bool("dump", false, "")
	noDisk := fs.Bool("no-disk", false, "")
	showVersion := fs.Bool("version", false, "")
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
			fmt.Fprintln(os.Stderr, "org.flatpark.Manager:", err)
			os.Exit(1)
		}
	default:
		if err := runGUI(*app); err != nil {
			fmt.Fprintln(os.Stderr, "org.flatpark.Manager:", err)
			os.Exit(1)
		}
	}
}

// newManager connects to the session's permission store (read only by
// --dump) and lists the apps.
func newManager() (*core.Manager, func()) {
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
	m, done := newManager()
	defer done()
	d, err := m.MakeDumpWith(app, core.DumpOptions{Disk: disk})
	if err != nil {
		return err
	}
	return d.Write(os.Stdout)
}
