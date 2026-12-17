// Package locales is the page's translations: one <code>.js file per UI
// language (see TRANSLATING.md). The list of supported languages is
// defined here and nowhere else: en (the page's source language, no file)
// plus every *.js file in this directory.
package locales

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Source is the language the page is written in: t("…") keys are English
// and no file is needed for it.
const Source = "en"

// SourceName is the source language's own name (for the settings list).
const SourceName = "English"

//go:embed *.js
var embedded embed.FS

// Files holds the locale files. Tests may replace it (an fstest.MapFS) to
// try an extra language without adding a real translation.
var Files fs.FS = embedded

// Lang is one language the settings offer: its code (the file name) and
// its own name (meta.name).
type Lang struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

var metaName = regexp.MustCompile(`(?s)export\s+const\s+meta\s*=\s*\{.*?\bname"?\s*:\s*"((?:[^"\\]|\\.)*)"`)

// MetaName reads the meta.name of one locale file.
func MetaName(fsys fs.FS, code string) (string, error) {
	data, err := fs.ReadFile(fsys, code+".js")
	if err != nil {
		return "", err
	}
	m := metaName.FindSubmatch(data)
	if m == nil {
		return "", fmt.Errorf("%s.js: no meta.name", code)
	}
	name, err := strconv.Unquote(`"` + string(m[1]) + `"`)
	if err != nil {
		return "", fmt.Errorf("%s.js: meta.name: %w", code, err)
	}
	if name == "" {
		return "", fmt.Errorf("%s.js: empty meta.name", code)
	}
	return name, nil
}

// files returns the sorted codes of the locale files in fsys.
func files(fsys fs.FS) []string {
	des, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range des {
		name := de.Name()
		code, ok := strings.CutSuffix(name, ".js")
		if !ok || de.IsDir() || code == "" || code == Source {
			continue
		}
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// Codes lists the UI language codes: "en" first, then each locale file,
// sorted.
func Codes() []string { return append([]string{Source}, files(Files)...) }

// List returns en with its own name, then every locale file with its
// meta.name (the settings page's language list).
func List() []Lang {
	out := []Lang{{Code: Source, Name: SourceName}}
	for _, code := range files(Files) {
		name, err := MetaName(Files, code)
		if err != nil {
			name = code
		}
		out = append(out, Lang{Code: code, Name: name})
	}
	return out
}

// Normalize turns a locale name into a language tag: "pt_BR.UTF-8" →
// "pt-BR", "zh_Hans" → "zh-Hans", "C" → "c" (no match anywhere).
func Normalize(locale string) string {
	if i := strings.IndexAny(locale, ".@"); i >= 0 {
		locale = locale[:i]
	}
	locale = strings.ReplaceAll(locale, "_", "-")
	if locale == "" {
		return ""
	}
	parts := strings.Split(locale, "-")
	parts[0] = strings.ToLower(parts[0])
	for i := 1; i < len(parts); i++ {
		switch len(parts[i]) {
		case 2, 3:
			parts[i] = strings.ToUpper(parts[i])
		case 4:
			parts[i] = strings.ToUpper(parts[i][:1]) + strings.ToLower(parts[i][1:])
		default:
			parts[i] = strings.ToLower(parts[i])
		}
	}
	return strings.Join(parts, "-")
}

func langPart(tag string) string {
	if i := strings.IndexByte(tag, '-'); i >= 0 {
		return tag[:i]
	}
	return tag
}

// Match returns the code among codes that a locale name asks for: an
// exact match first ("pt-BR"), then one by language part ("pt" for
// "pt_PT" when only pt-BR or pt is supported). "" when none.
func Match(locale string, codes []string) string {
	n := Normalize(locale)
	if n == "" {
		return ""
	}
	for _, c := range codes {
		if Normalize(c) == n {
			return c
		}
	}
	lang := langPart(n)
	for _, c := range codes {
		if langPart(Normalize(c)) == lang {
			return c
		}
	}
	return ""
}

// MatchAny returns the code of the first candidate in priority order that
// matches, "" when none does.
func MatchAny(candidates []string, codes []string) string {
	for _, cand := range candidates {
		if c := Match(cand, codes); c != "" {
			return c
		}
	}
	return ""
}
