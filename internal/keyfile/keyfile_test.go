package keyfile

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) *File {
	t.Helper()
	f, err := Parse([]byte(s))
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return f
}

// Unmodified files come back byte for byte, whatever their layout.
func TestRoundTripVerbatim(t *testing.T) {
	inputs := map[string]string{
		"empty":            "",
		"glib-layout":      "[Context]\nsockets=x11;wayland;\nfilesystems=home;\n\n[Session Bus Policy]\norg.a.B=talk\n",
		"crlf":             "[A]\r\nk=v\r\n\r\n[B]\r\nx=y\r\n",
		"no-final-newline": "[A]\nk=v",
		"spaces-around-eq": "[A]\nkey = value with trailing  \n  indented=1\n\tTabbed\t=\tx\n",
		"comments":         "# top comment\n\n[A]\n# about k\nk=v\n   # indented comment\n\n\n[B]\n#c\n",
		"duplicate-groups": "[A]\na=1\n[B]\nb=1\n[A]\na2=2\n",
		"duplicate-keys":   "[A]\nk=1\nk=2\n",
		"locale-keys":      "[Desktop Entry]\nName=App\nName[zh_CN]=应用\nName[sr@latin]=x\nName[de_DE.UTF-8]=y\n",
		"group-trailing":   "[A]   \t\nk=v\n",
		"only-comments":    "# a\n#b\n\n",
		"blank-with-cr":    "[A]\n\r\nk=v\n",
		"weird-values":     "[A]\nempty=\nlist=a\\;b;c;;\nesc=\\s\\n\\t\\r\\\\\nutf8=文档\neq=a=b=c\n",
		"lone-cr-last":     "[A]\nk=v\r",
	}
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			f := mustParse(t, in)
			if got := string(f.Bytes()); got != in {
				t.Fatalf("round trip changed the file\n--- in\n%q\n--- out\n%q", in, got)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	bad := []string{
		"k=v\n",                      // key before any group
		"[A]\njust text\n",           // not a pair, group or comment
		"[A]\n=value\n",              // empty key
		"[]\n",                       // empty group name
		"[A]\n[B[C]\n",               // '[' in group name
		"[A]\nkey [x]=1\n",           // space before locale
		"[A]\nkey[a b]=1\n",          // bad locale
		"[A]\nkey]=1\n",              // ']' in key
		"[A] junk\n",                 // text after ']'
		"[A]\nEncoding=ISO-8859-1\n", // unsupported encoding in the first group
		"[A\n",                       // unterminated group
		"[A]\nk=v\n[B]\n x y \n",     // not a pair
	}
	for _, in := range bad {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%q) succeeded", in)
		} else {
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Errorf("Parse(%q): %T, want *ParseError", in, err)
			}
		}
	}
	// Accepted by GLib too.
	good := []string{"[A]\n k=v\n", "[A]\nkey with spaces=1\n", "[A]\nName[zh_CN.UTF-8@x]=1\n", "[B]\nk=1\n[A]\nEncoding=ISO-8859-1\n", "[A]\nEncoding=utf-8\n", "[A=B]\n"}
	for _, in := range good {
		if _, err := Parse([]byte(in)); err != nil {
			t.Errorf("Parse(%q): %v", in, err)
		}
	}
}

func TestQueries(t *testing.T) {
	f := mustParse(t, "# c\n[A]\nk = v \nlist=a\\;b;;c;\nk=last\n[B]\nx=1\n[A]\nlater=yes\n")
	if got := f.Groups(); !reflect.DeepEqual(got, []string{"A", "B"}) {
		t.Errorf("Groups = %v", got)
	}
	keys, _ := f.Keys("A")
	if !reflect.DeepEqual(keys, []string{"k", "list", "k", "later"}) {
		t.Errorf("Keys(A) = %v", keys)
	}
	if v, _ := f.Value("A", "k"); v != "last" {
		t.Errorf("repeated key: Value = %q, want the last one", v)
	}
	if v, _ := f.String("A", "later"); v != "yes" {
		t.Errorf("key after a repeated group: %q", v)
	}
	l, err := f.StringList("A", "list")
	if err != nil || !reflect.DeepEqual(l, []string{"a;b", "", "c"}) {
		t.Errorf("StringList = %q, %v", l, err)
	}
	if _, err := f.Value("A", "missing"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("missing key: %v", err)
	}
	if _, err := f.Value("Z", "k"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("missing group: %v", err)
	}
	if !f.HasKey("A", "list") || f.HasKey("B", "k") || !f.HasGroup("B") {
		t.Error("HasKey/HasGroup")
	}
}

func TestEscapes(t *testing.T) {
	unesc := map[string]string{
		`\s\n\t\r\\`: " \n\t\r\\",
		`a b `:       "a b ",
		`x\sy`:       "x y",
	}
	for raw, want := range unesc {
		if got, err := Unescape(raw); err != nil || got != want {
			t.Errorf("Unescape(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{`a\`, `\x`, `a\;b`} {
		if _, err := Unescape(raw); err == nil {
			t.Errorf("Unescape(%q) succeeded", raw)
		}
	}
	lists := map[string][]string{
		"":          nil,
		";":         {""},
		"a;b;":      {"a", "b"},
		"a;b":       {"a", "b"},
		"a;;b;":     {"a", "", "b"},
		`a\;b;c`:    {"a;b", "c"},
		`\;`:        {";"},
		`\s;\\;\n;`: {" ", `\`, "\n"},
	}
	for raw, want := range lists {
		if got, err := SplitList(raw); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("SplitList(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	esc := []struct {
		in   string
		list bool
		want string
	}{
		{"  two", false, `\s\stwo`},
		{"a  b ", false, "a  b "},
		{"\tx\ty", false, `\tx` + "\ty"},
		{"a\nb\rc\\d", false, `a\nb\rc\\d`},
		{"a;b", false, "a;b"},
		{"a;b", true, `a\;b`},
		{"a; b", true, `a\;\sb`},
		{`\ x`, false, `\\ x`},
		{"", false, ""},
	}
	for _, c := range esc {
		if got := Escape(c.in, c.list); got != c.want {
			t.Errorf("Escape(%q, %v) = %q, want %q", c.in, c.list, got, c.want)
		}
	}
	if got := JoinList([]string{"a;b", " c", ""}); got != `a\;b;\sc;;` {
		t.Errorf("JoinList = %q", got)
	}
	// Escape and split are inverse.
	for _, items := range [][]string{{"a"}, {"with space", " lead", "semi;colon", `back\slash`, "new\nline"}} {
		got, err := SplitList(JoinList(items))
		if err != nil || !reflect.DeepEqual(got, items) {
			t.Errorf("SplitList(JoinList(%q)) = %q, %v", items, got, err)
		}
	}
}

// Edits follow GKeyFile: the expected outputs are what g_key_file_set_value,
// _remove_key and _remove_group produce on the same input.
func TestEdits(t *testing.T) {
	type edit func(f *File) error
	cases := []struct {
		name, in, want string
		edit           edit
	}{
		{"set-existing-in-place", "# c\n[A]\nx=1\nk = old\ny=2\n", "# c\n[A]\nx=1\nk=new\ny=2\n",
			func(f *File) error { return f.SetValue("A", "k", "new") }},
		{"set-keeps-crlf-elsewhere", "[A]\r\nk=1\r\nz=2\r\n", "[A]\r\nk=9\r\nz=2\r\n",
			func(f *File) error { return f.SetValue("A", "k", "9") }},
		{"add-after-last-key-before-trailing-blank", "[A]\nk=1\n# trailing\n\n[B]\nb=1\n", "[A]\nk=1\nnew=2\n# trailing\n\n[B]\nb=1\n",
			func(f *File) error { return f.SetValue("A", "new", "2") }},
		{"add-to-group-with-only-comments", "[A]\n# only a comment\n\n[B]\n", "[A]\nnew=1\n# only a comment\n\n[B]\n",
			func(f *File) error { return f.SetValue("A", "new", "1") }},
		{"add-group-separated-by-blank", "[A]\nk=1\n", "[A]\nk=1\n\n[B]\nb=2\n",
			func(f *File) error { return f.SetValue("B", "b", "2") }},
		{"add-group-after-blank", "[A]\nk=1\n\n", "[A]\nk=1\n\n[B]\nb=2\n",
			func(f *File) error { return f.SetValue("B", "b", "2") }},
		{"add-group-after-comment-no-blank", "[A]\nk=1\n# c\n", "[A]\nk=1\n# c\n[B]\nb=2\n",
			func(f *File) error { return f.SetValue("B", "b", "2") }},
		{"add-group-after-empty-group", "[A]\n", "[A]\n\n[B]\nb=2\n",
			func(f *File) error { return f.SetValue("B", "b", "2") }},
		{"add-first-group-after-top-comment", "# top\n", "# top\n[A]\nk=1\n",
			func(f *File) error { return f.SetValue("A", "k", "1") }},
		{"add-to-empty-file", "", "[A]\nk=1\n",
			func(f *File) error { return f.SetValue("A", "k", "1") }},
		{"add-after-missing-final-newline", "[A]\nk=1", "[A]\nk=1\nj=2\n",
			func(f *File) error { return f.SetValue("A", "j", "2") }},
		{"set-repeated-key-changes-last", "[A]\nk=1\nk=2\n", "[A]\nk=1\nk=3\n",
			func(f *File) error { return f.SetValue("A", "k", "3") }},
		{"add-to-repeated-group-goes-to-last-key", "[A]\na=1\n[B]\nb=1\n[A]\na2=2\n", "[A]\na=1\n[B]\nb=1\n[A]\na2=2\nnew=3\n",
			func(f *File) error { return f.SetValue("A", "new", "3") }},
		{"remove-key", "[A]\n# keep\nk=1\nj=2\n", "[A]\n# keep\nj=2\n",
			func(f *File) error { return f.RemoveKey("A", "k") }},
		{"remove-group-takes-trailing-lines", "[A]\na=1\n\n# about B\n[B]\nb=1\n\n# about C\n[C]\nc=1\n", "[A]\na=1\n\n# about B\n[C]\nc=1\n",
			func(f *File) error { return f.RemoveGroup("B") }},
		{"remove-repeated-group", "[A]\na=1\n[B]\nb=1\n[A]\na2=2\n", "[B]\nb=1\n",
			func(f *File) error { return f.RemoveGroup("A") }},
		{"remove-then-add-group", "[A]\na=1\n\n[B]\nb=1\n", "[A]\na=1\n\n[B]\nc=2\n",
			func(f *File) error {
				if err := f.RemoveGroup("B"); err != nil {
					return err
				}
				return f.SetValue("B", "c", "2")
			}},
		{"set-string-list", "[A]\n", "[A]\nl=a\\;b;\\sc;\n",
			func(f *File) error { return f.SetStringList("A", "l", []string{"a;b", " c"}) }},
		{"set-string", "[A]\n", "[A]\ns=\\sx\\ny\n",
			func(f *File) error { return f.SetString("A", "s", " x\ny") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := mustParse(t, c.in)
			if err := c.edit(f); err != nil {
				t.Fatal(err)
			}
			if got := string(f.Bytes()); got != c.want {
				t.Fatalf("got\n%q\nwant\n%q", got, c.want)
			}
			// The edited file parses back to the same bytes.
			if again := string(mustParse(t, string(f.Bytes())).Bytes()); again != c.want {
				t.Fatalf("reparse changed it: %q", again)
			}
		})
	}
}

func TestEditErrors(t *testing.T) {
	f := mustParse(t, "[A]\nk=1\n")
	if err := f.SetValue("A", "bad=key", "x"); err == nil {
		t.Error("invalid key accepted")
	}
	if err := f.SetValue("A[", "k", "x"); err == nil {
		t.Error("invalid group accepted")
	}
	if err := f.SetValue("A", "k", "two\nlines"); err == nil {
		t.Error("raw value with a newline accepted")
	}
	if err := f.RemoveKey("A", "nope"); !errors.Is(err, ErrKeyNotFound) {
		t.Errorf("RemoveKey: %v", err)
	}
	if err := f.RemoveGroup("Z"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("RemoveGroup: %v", err)
	}
	if got := string(f.Bytes()); got != "[A]\nk=1\n" {
		t.Errorf("failed edits changed the file: %q", got)
	}
}

func TestLocale(t *testing.T) {
	if got := LocaleVariants("zh_CN.UTF-8@x"); !reflect.DeepEqual(got, []string{
		"zh_CN.UTF-8@x", "zh_CN.UTF-8", "zh_CN@x", "zh_CN", "zh.UTF-8@x", "zh.UTF-8", "zh@x", "zh"}) {
		t.Errorf("LocaleVariants = %v", got)
	}
	if got := LocaleVariants("de"); !reflect.DeepEqual(got, []string{"de"}) {
		t.Errorf("LocaleVariants(de) = %v", got)
	}
	env := map[string]string{"LANG": "zh_CN.UTF-8", "LANGUAGE": "zh_TW:en"}
	got := LanguageNames(func(k string) string { return env[k] })
	if !reflect.DeepEqual(got, []string{"zh_TW", "zh", "en", "C"}) {
		t.Errorf("LanguageNames = %v", got)
	}
	delete(env, "LANGUAGE")
	got = LanguageNames(func(k string) string { return env[k] })
	if !reflect.DeepEqual(got, []string{"zh_CN.UTF-8", "zh_CN", "zh.UTF-8", "zh", "C"}) {
		t.Errorf("LanguageNames = %v", got)
	}

	f := mustParse(t, "[Desktop Entry]\nName=App\nName[zh_CN]=应用\nName[zh]=应用程序\nName[de]=Anwendung\n")
	for langs, want := range map[string]string{"zh_CN.UTF-8:zh_CN:zh": "应用", "zh_TW:zh": "应用程序", "fr:C": "App", "": "App"} {
		var l []string
		if langs != "" {
			l = strings.Split(langs, ":")
		}
		if got, _ := f.LocaleString("Desktop Entry", "Name", l); got != want {
			t.Errorf("LocaleString(%v) = %q, want %q", l, got, want)
		}
	}
}
