package gui

import "embed"

// Assets is the page: index.html, app.js, i18n.js, style.css, logo.svg;
// plain files, no build step.
//
//go:embed assets
var Assets embed.FS

// Title is the window's title in a UI language.
func Title(lang string) string {
	if lang == "zh" {
		return "FlatPark 管家"
	}
	return "FlatPark Manager"
}
