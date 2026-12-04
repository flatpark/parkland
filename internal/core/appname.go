package core

import (
	"strings"

	"github.com/flatpark/parkland/internal/appinfo"
	"github.com/flatpark/parkland/internal/installs"
)

// useMetainfoName replaces an app's name (its desktop file's Name, else its
// id) with its metainfo's <name>, which software centres show and which is
// often shorter ("Wine" against "Wine Windows Program Loader"). The name is
// Chinese when a Chinese locale comes before English in langs and there is
// a Chinese name, English otherwise. No metainfo, or a broken one, keeps
// the name: the about page reports the error.
func useMetainfoName(a *installs.App, langs []string) {
	info, err := appinfo.Load(a.DeployDir, a.ID)
	if err != nil {
		return
	}
	name := info.Name.En
	for _, l := range langs {
		if strings.HasPrefix(l, "zh") {
			if info.Name.Zh != "" {
				name = info.Name.Zh
			}
			break
		}
		if l == "C" || l == "en" || strings.HasPrefix(l, "en_") || strings.HasPrefix(l, "en.") {
			break
		}
	}
	if name != "" {
		a.Name = name
	}
}
