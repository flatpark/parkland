package gui

import (
	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/perms"
	"github.com/flatpark/parkland/internal/portal"
)

// BackendTexts lists every English text the Go side hands to the page for
// t(): Parkland's own permission catalogue and portal texts (perms,
// portal), and core's own texts (spawn levels' exposes, completion labels,
// catalogue-less row labels). The i18n tests require a translation for each
// of them in zh.js.
func BackendTexts() []string {
	var out []string
	out = append(out, perms.UITexts()...)
	out = append(out, portal.UITexts()...)
	out = append(out, core.UITexts()...)
	return out
}
