package keyfile

import "strings"

// LocaleVariants returns the lookup order GLib uses for one locale name
// (g_get_locale_variants): "zh_CN.UTF-8@x" gives zh_CN.UTF-8@x, zh_CN.UTF-8,
// zh_CN@x, zh_CN, zh.UTF-8@x, zh.UTF-8, zh@x, zh.
func LocaleVariants(locale string) []string {
	lang, terr, codeset, mod, ok := explodeLocale(locale)
	if !ok {
		return nil
	}
	var out []string
	add := func(parts ...string) { out = append(out, strings.Join(parts, "")) }
	if terr != "" && codeset != "" && mod != "" {
		add(lang, terr, codeset, mod)
	}
	if terr != "" && codeset != "" {
		add(lang, terr, codeset)
	}
	if terr != "" && mod != "" {
		add(lang, terr, mod)
	}
	if terr != "" {
		add(lang, terr)
	}
	if codeset != "" && mod != "" {
		add(lang, codeset, mod)
	}
	if codeset != "" {
		add(lang, codeset)
	}
	if mod != "" {
		add(lang, mod)
	}
	add(lang)
	return out
}

// explodeLocale splits language[_territory][.codeset][@modifier]; the
// separators stay attached to the parts, as in GLib's explode_locale.
func explodeLocale(locale string) (lang, terr, codeset, mod string, ok bool) {
	uscore := strings.IndexByte(locale, '_')
	dot := strings.IndexByte(locale, '.')
	at := strings.IndexByte(locale, '@')
	end := len(locale)
	if at >= 0 {
		mod = locale[at:]
		end = at
	}
	if dot >= 0 && dot < end {
		codeset = locale[dot:end]
		end = dot
	}
	if uscore >= 0 && uscore < end {
		terr = locale[uscore:end]
		end = uscore
	}
	lang = locale[:end]
	return lang, terr, codeset, mod, lang != ""
}

// LanguageNames is g_get_language_names for the given environment lookup:
// the first non-empty of LANGUAGE, LC_ALL, LC_MESSAGES, LANG (LANGUAGE may
// hold a colon-separated list), each expanded with LocaleVariants, then "C".
// GLib's locale.alias step is not applied.
func LanguageNames(getenv func(string) string) []string {
	var value string
	for _, name := range []string{"LANGUAGE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := getenv(name); v != "" {
			value = v
			break
		}
	}
	if value == "" {
		value = "C"
	}
	var out []string
	seen := map[string]bool{}
	for _, loc := range strings.Split(value, ":") {
		for _, v := range LocaleVariants(loc) {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	if !seen["C"] {
		out = append(out, "C")
	}
	return out
}
