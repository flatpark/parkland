package gui

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/flatpark/parkland/locales"
)

// Assets is the page: index.html, app.js, i18n.js, style.css, logo.svg;
// plain files, no build step. The translations are not here but in the
// top-level locales package; Page serves both.
//
//go:embed assets
var Assets embed.FS

// Page is what the window loads: assets/ at the root, and the translation
// files (locales.Files) under locales/, where i18n.js imports them from.
func Page() fs.FS {
	root, err := fs.Sub(Assets, "assets")
	if err != nil {
		panic(err)
	}
	return pageFS{root}
}

type pageFS struct{ root fs.FS }

func (p pageFS) Open(name string) (fs.File, error) {
	if name == "locales" {
		return locales.Files.Open(".")
	}
	if rest, ok := strings.CutPrefix(name, "locales/"); ok {
		return locales.Files.Open(rest)
	}
	return p.root.Open(name)
}

// Title is the window's title (the name needs no translation).
const Title = "Parkland"
