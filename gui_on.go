//go:build !nogui

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/flatpark/parkland/internal/gui"
	"github.com/flatpark/parkland/internal/portal"
)

// runGUI opens the window on app's page (an app id, "global" or "").
// A second launch hands its --app to this window, which switches to it
// (app may also be "settings"):
// the single-instance bus name is org.flatpark.Parkland.SingleInstance,
// which a Flatpak app may own under its own id without extra permissions.
func runGUI(app string) error {
	// GTK's default Vulkan renderer cannot import the dmabufs WebKit hands
	// it on some GPUs and falls back to reading every frame back; the GL
	// renderer imports them directly (the same fix as cellar's).
	if os.Getenv("GSK_RENDERER") == "" {
		os.Setenv("GSK_RENDERER", "gl")
	}
	p, done := newParkland()
	defer done()
	// flatpark-spawn: the apps switched on get their policy and shims
	// again (flatpark-spawn sync); only the window does this, not --dump.
	for _, err := range p.SpawnStartup() {
		fmt.Fprintln(os.Stderr, "org.flatpark.Parkland: flatpark-spawn:", err)
	}
	svc := gui.NewService(p, version, app)
	title := gui.Title(gui.Lang(os.Getenv))
	var win *application.WebviewWindow
	a := application.New(application.Options{
		Name:        title,
		Description: "Permissions of installed Flatpak apps",
		Services:    []application.Service{application.NewService(svc)},
		Assets:      application.AssetOptions{Handler: application.BundledAssetFileServer(gui.Assets)},
		Linux:       application.LinuxOptions{ApplicationID: gui.AppID},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: gui.AppID,
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				key := svc.SetStart(gui.AppArg(d.Args))
				if win != nil {
					win.Restore()
					win.Show()
					win.Focus()
				}
				if key != "" {
					application.Get().Event.Emit("select", key)
				}
			},
		},
	})
	svc.OpenURL = a.Browser.OpenURL
	svc.Quit = a.Quit
	svc.OpenDirectory = func(p string) error { return portal.OpenDirectory("", p, activationToken()) }
	svc.CopyText = func(text string) error {
		if !a.Clipboard.SetText(text) {
			return errors.New("the clipboard refused the text")
		}
		return nil
	}
	svc.SaveAs = func(name string) (string, error) {
		d := a.Dialog.SaveFile().SetFilename(name).CanCreateDirectories(true)
		if win != nil {
			d.AttachToWindow(win)
		}
		return d.PromptForSingleSelection()
	}
	win = a.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     title,
		Width:     1120,
		Height:    760,
		MinWidth:  760,
		MinHeight: 480,
		URL:       "/",
	})
	// The page's top rows are the title bar (titlebar.go).
	a.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		plainTitlebar(win)
	})
	return a.Run()
}
