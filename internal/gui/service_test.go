package gui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/core"
	"github.com/flatpark/parkland/internal/flatpaktest"
	"github.com/flatpark/parkland/internal/installs"
	"github.com/flatpark/parkland/internal/spawnpayload"
	"github.com/flatpark/parkland/locales"
)

var cjk = regexp.MustCompile(`[\p{Han}]`)

// localeCodes lists the translation files on disk (locales/*.js).
func localeCodes(t *testing.T) []string {
	t.Helper()
	des, err := os.ReadDir(filepath.Join("..", "..", "locales"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".js") {
			continue
		}
		out = append(out, strings.TrimSuffix(de.Name(), ".js"))
	}
	sort.Strings(out)
	if len(out) == 0 {
		t.Fatal("no locales/*.js")
	}
	return out
}

// localeTables reads one locale file: the English source → translation
// table and spawnconf's route reasons in that language.
func localeTables(t *testing.T, code string) (texts, reasons map[string]string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "locales", code+".js"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	// The meta line is not a translation table; cut it out so quoted keys
	// there could not be mistaken for entries.
	src = regexp.MustCompile(`(?s)export\s+const\s+meta\s*=\s*\{.*?\};`).ReplaceAllString(src, "")
	head, tail := src, ""
	if i := strings.Index(src, "export const reasons"); i >= 0 {
		head, tail = src[:i], src[i:]
	}
	pairs := regexp.MustCompile(`"((?:[^"\\]|\\.)*)":\s*"((?:[^"\\]|\\.)*)"`)
	split := func(s string) map[string]string {
		out := map[string]string{}
		for _, m := range pairs.FindAllStringSubmatch(s, -1) {
			out[m[1]] = m[2]
		}
		return out
	}
	return split(head), split(tail)
}

// spawnReasons is every spawnconf.Reason constant (a fixed list: add to it
// when spawnconf gains one).
func spawnReasons() []spawnconf.Reason {
	return []spawnconf.Reason{
		spawnconf.ReasonEmpty, spawnconf.ReasonOff, spawnconf.ReasonRelative,
		spawnconf.ReasonBadName, spawnconf.ReasonLocal, spawnconf.ReasonExplicit,
		spawnconf.ReasonNotListed, spawnconf.ReasonSandboxHas, spawnconf.ReasonPrivate,
		spawnconf.ReasonHostHas, spawnconf.ReasonHostLacks, spawnconf.ReasonExists,
		spawnconf.ReasonSandboxOnly, spawnconf.ReasonMissing, spawnconf.ReasonCommand,
	}
}

// jsLiterals returns the contents of every string literal in a JS source:
// comments are skipped, and a template literal's ${…} expressions are
// walked as code so the strings inside them count too.
func jsLiterals(src string) []string {
	type frame struct {
		tpl   bool // template literal text
		expr  bool // code inside ${…}
		brace int
	}
	var out []string
	stack := []frame{{}}
	i, n := 0, len(src)
	for i < n {
		f := &stack[len(stack)-1]
		c := src[i]
		if f.tpl {
			switch {
			case c == '\\':
				i += 2
			case c == '`':
				stack = stack[:len(stack)-1]
				i++
			case c == '$' && i+1 < n && src[i+1] == '{':
				stack = append(stack, frame{expr: true})
				i += 2
			default:
				i++
			}
			continue
		}
		switch {
		case c == '/' && i+1 < n && src[i+1] == '/':
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				i = n
			} else {
				i += j
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				i = n
			} else {
				i += j + 4
			}
		case c == '"' || c == '\'':
			j := i + 1
			for j < n && src[j] != c {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			out = append(out, src[i+1:min(j, n)])
			i = j + 1
		case c == '`':
			stack = append(stack, frame{tpl: true})
			i++
		case c == '{' && f.expr:
			f.brace++
			i++
		case c == '}' && f.expr:
			if f.brace == 0 {
				stack = stack[:len(stack)-1]
			} else {
				f.brace--
			}
			i++
		default:
			i++
		}
	}
	return out
}

// tableValues returns the string values of the object literal `const name = {…}`:
// every string that follows a colon, which is each value and no key.
func tableValues(t *testing.T, src, name string, want int) []string {
	t.Helper()
	i := strings.Index(src, "const "+name+" = {")
	if i < 0 {
		t.Fatalf("no table %s in app.js", name)
	}
	seg := src[i:]
	// to the closing brace of the object, skipping over string values
	depth, k := 0, strings.IndexByte(seg, '{')
outer:
	for ; k < len(seg); k++ {
		switch {
		case seg[k] == '/' && k+1 < len(seg) && seg[k+1] == '/':
			if j := strings.IndexByte(seg[k:], '\n'); j < 0 {
				k = len(seg)
			} else {
				k += j
			}
		case seg[k] == '/' && k+1 < len(seg) && seg[k+1] == '*':
			if j := strings.Index(seg[k+2:], "*/"); j < 0 {
				k = len(seg)
			} else {
				k += j + 3
			}
		case seg[k] == '"' || seg[k] == '\'':
			q := seg[k]
			for k++; k < len(seg) && seg[k] != q; k++ {
				if seg[k] == '\\' {
					k++
				}
			}
		case seg[k] == '{':
			depth++
		case seg[k] == '}':
			depth--
			if depth == 0 {
				break outer
			}
		}
	}
	if depth != 0 {
		t.Fatalf("table %s has no end", name)
	}
	re := regexp.MustCompile(`:\s*"((?:[^"\\\n]|\\.)*)"`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(seg[:k+1], -1) {
		out = append(out, m[1])
	}
	if len(out) < want {
		t.Fatalf("table %s: %d values, want at least %d", name, len(out), want)
	}
	return out
}

// The tables whose values go through t() by key at run time, and how many
// values each has.
var literalTables = map[string]int{
	"GROUPS": 11, "STATUS": 8, "PWANT": 3, "PWANT_TIP": 3, "FIELDS": 4,
	"BOPS": 3, "BOP_TIP": 3, "SKIP": 6, "WARN": 5, "HINTS": 7,
	"SOURCE": 5, "URLS": 9, "MODE": 3, "VIA": 5, "PRESET_DESC": 7,
}

// requiredTexts is what a complete translation covers: every t("…")
// literal with letters in it, every value of the tables t() looks up by
// key, and every text the Go backend hands to the page.
func requiredTexts(t *testing.T, src string) []string {
	t.Helper()
	set := map[string]bool{}
	letters := regexp.MustCompile(`[A-Za-z]`)
	tlit := regexp.MustCompile(`\bt\(\s*"((?:[^"\\\n]|\\.)*)"`)
	for _, m := range tlit.FindAllStringSubmatch(src, -1) {
		if letters.MatchString(m[1]) {
			set[m[1]] = true
		}
	}
	for name, want := range literalTables {
		for _, v := range tableValues(t, src, name, want) {
			set[v] = true
		}
	}
	for _, s := range BackendTexts() {
		set[s] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// TestI18n: every locales/<code>.js is a real translation file: its keys
// exist in app.js or come from the Go backend (or spawnconf, for reasons),
// its placeholders match, and it has a meta.name. Chinese must be complete;
// other languages may be partial (the page falls back to English and warns).
func TestI18n(t *testing.T) {
	data, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	used := map[string]bool{}
	for _, s := range jsLiterals(src) {
		used[s] = true
	}
	backend := map[string]bool{}
	for _, s := range BackendTexts() {
		backend[s] = true
	}
	if len(backend) < 50 {
		t.Fatalf("BackendTexts: only %d texts", len(backend))
	}
	ph := regexp.MustCompile(`\{\d+\}`)
	knownReasons := map[string]bool{}
	for _, r := range spawnReasons() {
		knownReasons[string(r)] = true
	}
	for _, code := range localeCodes(t) {
		texts, reasons := localeTables(t, code)
		if code == "zh" && len(texts) < 50 {
			t.Errorf("zh.js: only %d entries parsed", len(texts))
		}
		if name, err := locales.MetaName(os.DirFS(filepath.Join("..", "..", "locales")), code); err != nil || strings.TrimSpace(name) == "" {
			t.Errorf("%s.js: meta.name: %v", code, err)
		}
		for k, v := range texts {
			if !used[k] && !backend[k] {
				t.Errorf("%s.js: key %q is neither an app.js literal nor a backend text", code, k)
			}
			a, b := ph.FindAllString(k, -1), ph.FindAllString(v, -1)
			sort.Strings(a)
			sort.Strings(b)
			if strings.Join(a, " ") != strings.Join(b, " ") {
				t.Errorf("%s.js: placeholders differ: %q %v → %q %v", code, k, a, v, b)
			}
		}
		for k := range reasons {
			if !knownReasons[k] {
				t.Errorf("%s.js: reasons has a key spawnconf does not return: %q", code, k)
			}
		}
	}

	// Completeness is required for Chinese only.
	zh, _ := localeTables(t, "zh")
	req := requiredTexts(t, src)
	if len(zh) < 100 {
		t.Fatalf("zh.js: only %d entries parsed", len(zh))
	}
	for _, k := range req {
		if _, ok := zh[k]; !ok {
			t.Errorf("no Chinese for %q", k)
		}
	}

	// app.js is English: no Han left.
	if cjk.MatchString(src) {
		for n, line := range strings.Split(src, "\n") {
			if cjk.MatchString(line) {
				t.Errorf("app.js:%d has Chinese: %s", n+1, strings.TrimSpace(line))
			}
		}
	}
}

// TestI18nReasons: the reasons table is exactly what spawnconf can put in a
// Decision; zh must have all of them.
func TestI18nReasons(t *testing.T) {
	_, zh := localeTables(t, "zh")
	for _, r := range spawnReasons() {
		if _, ok := zh[string(r)]; !ok {
			t.Errorf("no Chinese for reason %q", r)
		}
	}
}

// TestI18nCoverage prints, for each language, how much of the required
// texts and reasons it covers and what is missing: go test ./internal/gui
// -run TestI18nCoverage -v (for translators). Only zh has to be complete.
func TestI18nCoverage(t *testing.T) {
	data, err := os.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	req := requiredTexts(t, string(data))
	reasons := spawnReasons()
	for _, code := range localeCodes(t) {
		texts, rs := localeTables(t, code)
		var missing, missingR []string
		for _, k := range req {
			if _, ok := texts[k]; !ok {
				missing = append(missing, k)
			}
		}
		for _, r := range reasons {
			if _, ok := rs[string(r)]; !ok {
				missingR = append(missingR, string(r))
			}
		}
		pct := 100 * float64(len(req)-len(missing)) / float64(len(req))
		rpct := 100 * float64(len(reasons)-len(missingR)) / float64(len(reasons))
		t.Logf("%s: %d/%d texts (%.1f%%), %d/%d reasons (%.1f%%)", code,
			len(req)-len(missing), len(req), pct, len(reasons)-len(missingR), len(reasons), rpct)
		for _, k := range missing {
			t.Logf("  missing text: %q", k)
		}
		for _, k := range missingR {
			t.Logf("  missing reason: %q", k)
		}
		if code == "zh" && (len(missing) > 0 || len(missingR) > 0) {
			t.Errorf("zh.js is incomplete (%d texts, %d reasons missing)", len(missing), len(missingR))
		}
	}
}

// TestAssetsEmbed: the page the window loads carries the translation files
// too, at locales/ where i18n.js imports them, and the locales list sees them.
func TestAssetsEmbed(t *testing.T) {
	page := Page()
	for _, name := range []string{"index.html", "app.js", "i18n.js", "locales/zh.js"} {
		if _, err := fs.ReadFile(page, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, code := range localeCodes(t) {
		if _, err := fs.ReadFile(page, "locales/"+code+".js"); err != nil {
			t.Errorf("locales/%s.js not embedded: %v", code, err)
		}
		if !strings.Contains(strings.Join(locales.Codes(), " "), code) {
			t.Errorf("locales.Codes does not list %q", code)
		}
	}
}

// TestNoEllipsis: button and menu labels never end in an ellipsis.
func TestNoEllipsis(t *testing.T) {
	data, _ := os.ReadFile("assets/app.js")
	re := regexp.MustCompile(`<button[^>]*>([^<]*)</button>`)
	for _, m := range re.FindAllStringSubmatch(string(data), -1) {
		if strings.Contains(m[1], "…") || strings.Contains(m[1], "...") {
			t.Errorf("button label with an ellipsis: %s", m[0])
		}
	}
	for _, code := range localeCodes(t) {
		texts, _ := localeTables(t, code)
		for k, v := range texts {
			for _, s := range []string{k, v} {
				if strings.HasSuffix(s, "…") || strings.HasSuffix(s, "...") {
					t.Errorf("%s.js: text ends in an ellipsis: %q", code, s)
				}
			}
		}
	}
}

func envOf(kv ...string) func(string) string {
	m := map[string]string{}
	for _, s := range kv {
		k, v, _ := strings.Cut(s, "=")
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

func TestLang(t *testing.T) {
	for env, want := range map[string]string{
		"LANG=zh_CN.UTF-8":                 "zh",
		"LANG=en_US.UTF-8":                 "en",
		"LANGUAGE=zh_TW:en":                "zh",
		"LC_ALL=de_DE.UTF-8 LANG=zh_CN":    "en",
		"":                                 "en",
		"FPM_LANG=zh LANG=en_US.UTF-8":     "zh",
		"LC_MESSAGES=zh_CN.UTF-8 LANG=C":   "zh",
		"LANGUAGE=C:zh_CN LANG=zh_CN.UTF8": "zh",
	} {
		m := envOf(strings.Fields(env)...)
		if got := Lang(m); got != want {
			t.Errorf("%q: %s, want %s", env, got, want)
		}
	}
	// With more languages the same rules apply: an exact code first, then
	// the language part, then the next candidate.
	codes := []string{"en", "zh", "de", "pt-BR"}
	for env, want := range map[string]string{
		"LANG=pt_BR.UTF-8":             "pt-BR",
		"LANG=pt_PT.UTF-8":             "pt-BR",
		"LANG=de_DE.UTF-8":             "de",
		"LANG=fr_FR.UTF-8":             "en",
		"FPM_LANG=pt_BR":               "pt-BR",
		"LANGUAGE=fr:de_DE LANG=zh_CN": "de",
		"LANG=zh_TW.UTF-8":             "zh",
		"FPM_LANG=xx LANG=de_DE.UTF-8": "de",
		"LANGUAGE=pt_BR:de LANG=zh_CN": "pt-BR",
		"FPM_LANG=de LANG=en_US.UTF-8": "de",
	} {
		if got := langIn(envOf(strings.Fields(env)...), codes); got != want {
			t.Errorf("%q with %v: %s, want %s", env, codes, got, want)
		}
	}
	// An exact regional code wins over the bare language when both exist.
	if got := langIn(envOf("LANG=zh_TW.UTF-8"), []string{"en", "zh", "zh-TW"}); got != "zh-TW" {
		t.Errorf("zh_TW with zh-TW file: %s", got)
	}
}

// TestExtraLocale: a new language is one file under locales/ (here a
// fstest.MapFS in place of the embedded files): the list, Lang matching and
// the prefs check all take it, with no Go change.
func TestExtraLocale(t *testing.T) {
	old := locales.Files
	defer func() { locales.Files = old }()
	zh, err := os.ReadFile(filepath.Join("..", "..", "locales", "zh.js"))
	if err != nil {
		t.Fatal(err)
	}
	locales.Files = fstest.MapFS{
		"zh.js": &fstest.MapFile{Data: zh},
		"xx.js": &fstest.MapFile{Data: []byte("export const meta = { name: \"Testish\" };\n\nconst xx = {\n  \"Parkland\": \"Parkland\",\n  \"Global settings\": \"Testish global\",\n};\n\nexport default xx;\n\nexport const reasons = {};\n")},
	}
	codes := locales.Codes()
	if codes[0] != "en" || !strings.Contains(" "+strings.Join(codes, " ")+" ", " xx ") {
		t.Fatalf("locales.Codes = %v, want en and xx", codes)
	}
	var name string
	for _, l := range locales.List() {
		if l.Code == "xx" {
			name = l.Name
		}
	}
	if name != "Testish" {
		t.Errorf("locales.List: xx name %q, want Testish", name)
	}
	if got := Lang(envOf("FPM_LANG=xx")); got != "xx" {
		t.Errorf("FPM_LANG=xx: %s", got)
	}
	if got := Lang(envOf("LANG=xx_YY.UTF-8")); got != "xx" {
		t.Errorf("LANG=xx_YY.UTF-8: %s", got)
	}
	if got := Lang(envOf("LANG=en_US.UTF-8")); got != "en" {
		t.Errorf("LANG=en_US.UTF-8 with xx: %s", got)
	}
	if !validPrefs(Prefs{Lang: "xx"}) || !validPrefs(Prefs{Lang: "en"}) || validPrefs(Prefs{Lang: "yy"}) {
		t.Errorf("validPrefs does not take the new locale")
	}
	home := t.TempDir()
	p := core.New(core.Options{Env: installs.Env{Getenv: func(string) string { return "" }, Home: home}, FlatpakVersion: "1.18.6"})
	s := NewService(p, "test", "")
	s.ConfigDir = filepath.Join(home, "cfg")
	e, err := s.SetPrefs(Prefs{Lang: "xx"})
	if err != nil || e.Lang != "xx" {
		t.Errorf("SetPrefs(xx): %v %+v", err, e)
	}
	found := false
	for _, l := range s.Env().Languages {
		if l.Code == "xx" && l.Name == "Testish" {
			found = true
		}
	}
	if !found {
		t.Errorf("Env.Languages lacks xx: %+v", s.Env().Languages)
	}
}

func TestAppArg(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"org.flatpark.Parkland", "--app", "org.x.Y"}, "org.x.Y"},
		{[]string{"m", "--app=global"}, "global"},
		{[]string{"m", "--dump"}, ""},
		{[]string{"m", "--app"}, ""},
	} {
		if got := AppArg(c.args); got != c.want {
			t.Errorf("%q: %q", c.args, got)
		}
	}
}

func pngIcon(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for x := 0; x < 64; x++ {
		for y := 0; y < 64; y++ {
			img.Set(x, y, color.RGBA{30, 110, 90, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestServiceFlow(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.Icon", Metadata: "[Application]\nname=org.example.Icon\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n[Context]\nsockets=wayland;\n",
		Desktop: "[Desktop Entry]\nType=Application\nName=Icon App\nIcon=org.example.Icon\n", Icon: pngIcon(t)}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0")})
	s := NewService(p, "test", "org.example.Icon")
	s.ConfigDir = filepath.Join(fp.Root, "cfg")

	e := s.Env()
	if e.Start != "user/org.example.Icon" || e.IntroSeen {
		t.Errorf("env %+v", e)
	}
	if err := s.IntroSeen(); err != nil || !s.Env().IntroSeen {
		t.Errorf("intro: %v", err)
	}
	if s.SetStart("org.example.Missing") != "" {
		t.Error("a missing app resolved")
	}
	if u := s.Icon("user/org.example.Icon"); !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Errorf("icon %q", u)
	}
	d, err := s.Detail("user/org.example.Icon")
	if err != nil {
		t.Fatal(err)
	}
	r := s.Apply(d.Key, core.Edit{Op: "toggle", Entry: "share:network", On: true, Revision: d.Revision})
	if r.Error != "" || !r.Detail.HasOverride {
		t.Fatalf("apply: %+v", r)
	}
	// A stale page: refused, with the disk's page.
	r2 := s.Apply(d.Key, core.Edit{Op: "toggle", Entry: "device:kvm", On: true, Revision: d.Revision})
	if !r2.Conflict || r2.Detail == nil {
		t.Errorf("stale apply: %+v", r2)
	}
	if f := s.Focus(d.Key); len(f.Changed) != 0 || len(f.List) != 1 {
		t.Errorf("focus without changes: %+v", f)
	}
	fp.Override(t, false, "org.example.Icon", nil, "--socket=x11")
	if f := s.Focus(d.Key); len(f.Changed) == 0 || f.Detail == nil {
		t.Errorf("focus after an outside change: %+v", f)
	}
	if r := s.Reset(d.Key); r.Error != "" || r.Detail.HasOverride {
		t.Errorf("reset: %+v", r)
	}
	if p := s.SetPortal(d.Key, "camera", "yes"); p.Error == "" {
		t.Error("portal without a store succeeded")
	}
	if err := s.Open("http://example.com"); err == nil {
		t.Error("opened a non-https link")
	}
	if _, err := s.Route(d.Key, core.RouteQuery{Command: "git"}); err != nil {
		t.Error(err)
	}

	// The flatpark-spawn switch on an app's page: on, then off again.
	d, _ = s.Detail(d.Key)
	if d.Spawn == nil || d.Spawn.On || d.Spawn.Carried != "0.4.0" {
		t.Fatalf("spawn panel: %+v", d.Spawn)
	}
	if pv, err := s.PreviewSpawn(d.Key, core.SpawnEdit{Op: "on"}); err != nil || !pv.Talk || pv.Level != "fallback" {
		t.Errorf("preview on: %+v %v", pv, err)
	}
	sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "on", Stamp: d.Spawn.Stamp, Revision: d.Revision})
	if sr.Error != "" || !sr.Effect.SwitchedOn || !sr.Detail.Spawn.On || sr.Detail.Spawn.Version != "0.4.0" {
		t.Fatalf("on: %+v", sr)
	}
	if sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "off", Stamp: d.Spawn.Stamp, Revision: d.Revision}); sr.Code != "conflict" {
		t.Errorf("stale off: %+v", sr)
	}
	d = sr.Detail
	if sr := s.SetSpawn(d.Key, core.SpawnEdit{Op: "off", Stamp: d.Spawn.Stamp, Revision: d.Revision}); sr.Error != "" || sr.Detail.Spawn.On || sr.Detail.HasOverride {
		t.Errorf("off: %+v", sr)
	}

	// The flatpark-spawn settings on the global page (always there), and
	// the codes the page words its messages by.
	g, _ := s.Detail("global")
	if g.Spawn == nil || g.Spawn.Root != sp.Root {
		t.Fatalf("global spawn tab: %+v", g.Spawn)
	}
	sr = s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "listed", Stamp: g.Spawn.Stamp})
	if sr.Error != "" || sr.Effect == nil || !sr.Effect.Global || sr.Detail.Spawn.Default != "listed" {
		t.Errorf("default: %+v", sr)
	}
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "full", Stamp: g.Spawn.Stamp}); sr.Code != "conflict" || sr.Detail == nil {
		t.Errorf("stale: %+v", sr)
	}
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "off", Stamp: sr.Detail.Spawn.Stamp}); sr.Error == "" {
		t.Errorf("default off: %+v", sr)
	}
	os.WriteFile(sp.Config, []byte("default: !!str full\n"), 0o644)
	g, _ = s.Detail("global")
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "explicit", Stamp: g.Spawn.Stamp}); sr.Code != "layout" {
		t.Errorf("layout: %+v", sr)
	}
	os.WriteFile(sp.Config, []byte("default: [\n"), 0o644)
	g, _ = s.Detail("global")
	if sr := s.SetSpawn("global", core.SpawnEdit{Op: "level", Level: "explicit", Stamp: g.Spawn.Stamp}); sr.Code != "invalid" || g.Spawn.Editable {
		t.Errorf("invalid: %+v", sr)
	}
}

// TestServiceGlobalDeny: the global page's layer edits through the
// service: preview, apply, undo, clear, recover.
func TestServiceGlobalDeny(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.X", Metadata: "[Application]\nname=org.example.X\nruntime=org.freedesktop.Platform/x86_64/26.08\n\n[Context]\nsockets=x11;\n"}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0")})
	s := NewService(p, "test", "")
	g, _ := s.Detail(core.GlobalKey)
	e := core.Edit{Op: "layer", Entry: "socket:x11", Value: "deny", Revision: g.Revision}
	pv := s.PreviewGlobal(e)
	if pv.Error != "" || len(pv.Preview.Affected) != 1 || pv.Preview.Affected[0].Hints[0] != "no-display" {
		t.Fatalf("preview %+v", pv)
	}
	r := s.Apply(core.GlobalKey, e)
	if r.Error != "" || r.Detail.Summary.Denied != 1 || !r.Detail.Summary.CanUndo {
		t.Fatalf("apply %+v", r)
	}
	if r := s.UndoGlobal(); r.Error != "" || r.Detail.HasOverride {
		t.Errorf("undo %+v", r)
	}
	if r := s.UndoGlobal(); r.Error == "" || r.Detail == nil {
		t.Errorf("second undo %+v", r)
	}
	r = s.Apply(core.GlobalKey, e)
	if r := s.ClearGlobalDenies("stale"); !r.Conflict {
		t.Errorf("stale clear %+v", r)
	}
	if r := s.ClearGlobalDenies(r.Detail.Revision); r.Error != "" || r.Detail.Summary.Denied != 0 {
		t.Errorf("clear %+v", r)
	}
	path := p.Paths().UserAppOverridePath("")
	os.WriteFile(path, []byte("[Context\n"), 0o644)
	g, _ = s.Detail(core.GlobalKey)
	if pv := s.PreviewGlobal(core.Edit{Op: "layer", Entry: "socket:x11", Value: "deny", Revision: g.Revision}); !pv.Broken {
		t.Errorf("broken preview %+v", pv)
	}
	if r := s.RecoverGlobal(g.Revision); r.Error != "" || len(r.Detail.Errors) != 0 {
		t.Errorf("recover %+v", r)
	}
}

// TestServiceDiskAndUninstall: the Disk tab's calls, opening only data
// directories, and uninstall through an injected runner (nothing runs).
func TestServiceDiskAndUninstall(t *testing.T) {
	flatpaktest.Skip(t)
	fp := flatpaktest.New(t)
	fp.Install(t, flatpaktest.App{ID: "org.example.Disk", Metadata: "[Application]\nname=org.example.Disk\nruntime=org.freedesktop.Platform/x86_64/26.08\n"}, false)
	env := map[string]string{}
	for _, kv := range fp.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	data := filepath.Join(fp.Home, ".var", "app", "org.example.Disk")
	os.MkdirAll(filepath.Join(data, "config"), 0o755)
	os.WriteFile(filepath.Join(data, "config", "x"), []byte("hello"), 0o644)
	os.MkdirAll(filepath.Join(fp.Home, ".var", "app", "org.example.Gone"), 0o755)
	var ran [][]string
	sp := spawnconf.PathsIn(filepath.Join(fp.Root, "spawn-root"))
	p := core.New(core.Options{Env: installs.Env{Getenv: func(k string) string { return env[k] }, Home: fp.Home},
		FlatpakVersion: "1.18.6", SpawnRoot: sp.Root, SpawnPayload: spawnpayload.Fake("0.4.0"),
		Run: func(_ context.Context, argv []string) (string, int, error) {
			ran = append(ran, argv)
			return "done\n", 0, nil
		}})
	s := NewService(p, "test", "")
	var opened []string
	s.OpenDirectory = func(p string) error { opened = append(opened, p); return nil }

	key := "user/org.example.Disk"
	if _, err := s.AppDisk(key, true); err != nil {
		t.Fatal(err)
	}
	s.GlobalDisk(true)
	for i := 0; i < 200; i++ {
		d, _ := s.AppDisk(key, false)
		g := s.GlobalDisk(false)
		if !d.Running && !g.Running {
			if d.Data.Size.Bytes != 5 || len(g.Leftovers) != 1 || g.Leftovers[0].ID != "org.example.Gone" {
				t.Errorf("disk %+v leftovers %+v", d.Data, g.Leftovers)
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := s.DiskRefresh(core.GlobalKey); err != nil {
		t.Error(err)
	}
	if err := s.OpenDir(data); err != nil || len(opened) != 1 || opened[0] != data {
		t.Errorf("open %v %v", err, opened)
	}
	for _, bad := range []string{"/etc", fp.Home, filepath.Join(data, "config")} {
		if err := s.OpenDir(bad); err == nil {
			t.Errorf("opened %s", bad)
		}
	}
	if len(opened) != 1 {
		t.Errorf("opened %v", opened)
	}

	// Outside a sandbox the host's flatpak runs directly (here: the stub).
	u, err := s.UninstallInfo(key)
	if err != nil || !u.Management.Active || !u.DataExists {
		t.Fatalf("info %+v %v", u, err)
	}
	r := s.Uninstall(key, core.UninstallOptions{})
	if r.Error != "" || !r.OK || len(ran) != 1 || strings.Join(ran[0], " ") != "flatpak uninstall -y --noninteractive --user app/org.example.Disk/x86_64/stable" || len(r.List) != 1 {
		t.Errorf("uninstall %+v ran %v", r, ran)
	}
}

// TestPrefsAndRestart: the settings page's language and theme are kept
// and change Env's language; Restart starts the new Parkland on the shown
// page before it quits.
func TestPrefsAndRestart(t *testing.T) {
	home := t.TempDir()
	p := core.New(core.Options{Env: installs.Env{Getenv: func(string) string { return "" }, Home: home}, FlatpakVersion: "1.18.6"})
	s := NewService(p, "test", SettingsKey)
	s.ConfigDir = filepath.Join(home, "cfg")
	s.lang = "zh"

	if e := s.Env(); e.Start != SettingsKey || e.Lang != "zh" || e.Prefs != (Prefs{}) {
		t.Errorf("env %+v", e)
	}
	e, err := s.SetPrefs(Prefs{Lang: "en", Theme: "dark"})
	if err != nil || e.Lang != "en" || e.SystemLang != "zh" || e.Prefs.Theme != "dark" {
		t.Errorf("set: %v %+v", err, e)
	}
	if _, err := s.SetPrefs(Prefs{Theme: "blue"}); err == nil || s.Env().Prefs.Theme != "dark" {
		t.Errorf("an invalid theme was taken: %v", err)
	}
	os.WriteFile(s.prefsFile(), []byte("{broken"), 0o644)
	if e := s.Env(); e.Lang != "zh" || e.Prefs != (Prefs{}) {
		t.Errorf("a broken file: %+v", e)
	}

	s.Spawn, s.Quit = nil, nil
	if s.Restart("global") == nil {
		t.Error("restarted without a window")
	}
	var argv []string
	quit := make(chan bool, 1)
	s.Spawn = func(a []string) error { argv = a; return nil }
	s.Quit = func() { quit <- true }
	if err := s.Restart("user/org.x.Y"); err != nil {
		t.Fatal(err)
	}
	<-quit
	if len(argv) != 4 || argv[1] != "--restarted" || AppArg(argv) != "user/org.x.Y" {
		t.Errorf("argv %q", argv)
	}
	s.Spawn = func([]string) error { return os.ErrPermission }
	s.Quit = func() { t.Error("quit after a failed spawn") }
	if s.Restart("") == nil {
		t.Error("no error from a failed spawn")
	}
}
