package core

import (
	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/locales"
)

// useMetainfoName replaces an app's name (its desktop file's Name, else its
// id) with its metainfo's <name>, which software centres show and which is
// often shorter ("Wine" against "Wine Windows Program Loader"). The name is
// in the first of langs (keyfile.LanguageNames) that matches a supported UI
// language and has a name in the metainfo, English otherwise. No metainfo,
// or a broken one, keeps the name: the about page reports the error.
//
// nameOverrides wins over both: apps whose every source of a name is ugly.
func useMetainfoName(a *installs.App, langs []string) {
	if n, ok := nameOverrides[a.ID]; ok {
		a.Name = n
		return
	}
	info, err := appinfo.Load(a.DeployDir, a.ID)
	if err != nil {
		return
	}
	codes := locales.Codes()
	name := ""
	for _, l := range langs {
		if code := locales.Match(l, codes); code != "" {
			name = info.Name[code]
			break
		}
	}
	if name == "" {
		name = info.Name[locales.Source]
	}
	if name != "" {
		a.Name = name
	}
}

// nameOverrides are display names for apps with no usable name anywhere.
var nameOverrides = map[string]string{
	// Flathub's metainfo and AppStream catalogue both say "Flatpak Builder
	// Flatpak", and there is no desktop file.
	"org.flatpak.Builder": "Flatpak Builder",
}
