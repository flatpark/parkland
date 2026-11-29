// Package keyfile reads and writes GLib key files (the format of flatpak
// metadata, overrides, .desktop files and installations.d configuration).
//
// The behaviour follows GLib's GKeyFile (glib/gkeyfile.c, GLib 2.90.1) as
// documented in the Desktop Entry spec and the GKeyFile API docs:
//
//   - lines are comments (first non-blank character '#', or blank), group
//     headers ("[name]", trailing blanks allowed) or "key=value" pairs (blanks
//     around '=' are dropped, trailing blanks of the value are kept);
//   - values use the escapes \s \n \t \r \\, lists are separated by ';' and a
//     literal ';' inside a list item is written "\;";
//   - localised keys look like "Name[zh_CN]".
//
// Unlike GKeyFile, a File keeps every line's original bytes. Writing a File
// that was not modified reproduces the input exactly (including CRLF line
// ends, a missing final newline, blanks around '=', duplicate groups and
// keys). Each mutation changes only the lines GKeyFile itself would change,
// and lines are emitted in the same order GKeyFile would emit them for a
// file in GLib's own layout, so a file written by GLib and edited here is
// byte-identical to the same edit done by GLib.
package keyfile

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ListSeparator is GKeyFile's default list separator.
const ListSeparator = ';'

var (
	// ErrGroupNotFound reports a missing group.
	ErrGroupNotFound = errors.New("group not found")
	// ErrKeyNotFound reports a missing key.
	ErrKeyNotFound = errors.New("key not found")
)

// ParseError is a syntax error in a key file.
type ParseError struct {
	Line int // 1-based
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// ValueError reports a value that cannot be unescaped.
type ValueError struct {
	Group, Key string
	Msg        string
}

func (e *ValueError) Error() string {
	return fmt.Sprintf("[%s] %s: %s", e.Group, e.Key, e.Msg)
}

type lineKind uint8

const (
	kindComment lineKind = iota // comment or blank line
	kindHeader                  // [group]
	kindPair                    // key=value
)

type line struct {
	kind  lineKind
	text  string // the line as written, without its terminator
	eol   string // "\n", "\r\n" or "" (last line without newline)
	group *group // owning group; nil for comments before the first group
	key   string // kindPair: key as GLib stores it (no surrounding blanks)
	value string // kindPair: raw (escaped) value
}

type group struct {
	name   string
	header *line
	lookup map[string]*line // GKeyFileGroup.lookup_map: the pair a key resolves to
}

// File is a parsed key file. The zero value is not usable; use New or Parse.
type File struct {
	lines  []*line
	groups []*group // logical order (order of first appearance)
	byName map[string]*group
}

// New returns an empty key file (g_key_file_new).
func New() *File {
	return &File{byName: map[string]*group{}}
}

// Parse parses data with GKeyFile's rules (g_key_file_load_from_data) while
// keeping translations and comments (G_KEY_FILE_KEEP_COMMENTS |
// G_KEY_FILE_KEEP_TRANSLATIONS, which is also what round-tripping needs).
func Parse(data []byte) (*File, error) {
	f := New()
	var cur *group
	lineNo := 0
	for len(data) > 0 {
		lineNo++
		var text, eol string
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			text, eol = string(data[:i]), "\n"
			data = data[i+1:]
		} else {
			text = string(data)
			data = nil
		}
		content := text
		if eol == "\n" && strings.HasSuffix(content, "\r") {
			content = content[:len(content)-1]
			text, eol = content, "\r\n"
		}
		l := &line{text: text, eol: eol}
		if err := f.parseLine(l, content, &cur); err != nil {
			return nil, &ParseError{Line: lineNo, Msg: err.Error()}
		}
		f.lines = append(f.lines, l)
	}
	return f, nil
}

func isASCIISpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	}
	return false
}

// parseLine is g_key_file_parse_line. GLib works on C strings, so anything
// after a NUL byte is invisible to it.
func (f *File) parseLine(l *line, content string, cur **group) error {
	if i := strings.IndexByte(content, 0); i >= 0 {
		content = content[:i]
	}
	start := 0
	for start < len(content) && isASCIISpace(content[start]) {
		start++
	}
	s := content[start:]
	switch {
	case s == "" || s[0] == '#':
		l.kind = kindComment
		l.group = *cur
		return nil
	case lineIsGroup(s):
		end := strings.LastIndexByte(s, ']')
		name := s[1:end]
		if !IsGroupName(name) {
			return fmt.Errorf("invalid group name: %s", name)
		}
		l.kind = kindHeader
		g := f.byName[name]
		if g == nil {
			g = &group{name: name, header: l, lookup: map[string]*line{}}
			f.byName[name] = g
			f.groups = append(f.groups, g)
		}
		l.group = g
		*cur = g
		return nil
	case strings.IndexByte(s, '=') > 0:
		if *cur == nil {
			return errors.New("key file does not start with a group")
		}
		eq := strings.IndexByte(s, '=')
		keyEnd := eq
		for keyEnd > 0 && isASCIISpace(s[keyEnd-1]) {
			keyEnd--
		}
		key := s[:keyEnd]
		if !IsKeyName(key) {
			return fmt.Errorf("invalid key name: %s", key)
		}
		v := eq + 1
		for v < len(s) && isASCIISpace(s[v]) {
			v++
		}
		value := s[v:]
		if *cur == f.groups[0] && key == "Encoding" && !strings.EqualFold(value, "UTF-8") {
			return fmt.Errorf("key file contains unsupported encoding %q", value)
		}
		l.kind = kindPair
		l.group = *cur
		l.key = key
		l.value = value
		(*cur).lookup[key] = l
		return nil
	}
	return fmt.Errorf("key file contains line %q which is not a key-value pair, group, or comment", content)
}

// lineIsGroup is g_key_file_line_is_group: "[" ... "]" with only blanks after.
func lineIsGroup(s string) bool {
	if s == "" || s[0] != '[' {
		return false
	}
	end := strings.IndexByte(s[1:], ']')
	if end < 0 {
		return false
	}
	rest := s[end+2:]
	return strings.Trim(rest, " \t") == ""
}

// IsGroupName is g_key_file_is_group_name.
func IsGroupName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == '[' || c == ']' || c < 0x20 || c == 0x7f {
			return false
		}
	}
	return true
}

// IsKeyName is g_key_file_is_key_name: no '=', '[' or ']' except a trailing
// "[locale]" made of alphanumerics and "-_.@", no leading or trailing space.
func IsKeyName(key string) bool {
	q := 0
	for q < len(key) && key[q] != '=' && key[q] != '[' && key[q] != ']' {
		q++
	}
	if q == 0 {
		return false
	}
	if key[0] == ' ' || key[q-1] == ' ' {
		return false
	}
	if q < len(key) && key[q] == '[' {
		q++
		for q < len(key) {
			r, size := utf8.DecodeRuneInString(key[q:])
			if r == utf8.RuneError && size <= 1 {
				break
			}
			if !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsNumber(r) || r == '-' || r == '_' || r == '.' || r == '@') {
				break
			}
			q += size
		}
		if q >= len(key) || key[q] != ']' {
			return false
		}
		q++
	}
	return q == len(key)
}

// Bytes serialises the file. Unmodified lines are written as they were read.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range f.lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return b.Bytes()
}

// Groups returns group names in order (g_key_file_get_groups).
func (f *File) Groups() []string {
	out := make([]string, len(f.groups))
	for i, g := range f.groups {
		out[i] = g.name
	}
	return out
}

// HasGroup reports whether the group exists.
func (f *File) HasGroup(name string) bool { return f.byName[name] != nil }

// Keys returns the keys of a group in file order, including repeated keys
// (g_key_file_get_keys).
func (f *File) Keys(groupName string) ([]string, error) {
	g := f.byName[groupName]
	if g == nil {
		return nil, fmt.Errorf("%w: %s", ErrGroupNotFound, groupName)
	}
	var out []string
	for _, l := range f.lines {
		if l.kind == kindPair && l.group == g {
			out = append(out, l.key)
		}
	}
	return out, nil
}

// HasKey reports whether the group has the key (g_key_file_has_key).
func (f *File) HasKey(groupName, key string) bool {
	g := f.byName[groupName]
	return g != nil && g.lookup[key] != nil
}

// Value returns the raw, still escaped value (g_key_file_get_value).
// When a key is repeated, the last one wins, as in GLib.
func (f *File) Value(groupName, key string) (string, error) {
	g := f.byName[groupName]
	if g == nil {
		return "", fmt.Errorf("%w: %s", ErrGroupNotFound, groupName)
	}
	l := g.lookup[key]
	if l == nil {
		return "", fmt.Errorf("%w: [%s] %s", ErrKeyNotFound, groupName, key)
	}
	return l.value, nil
}

// String returns the unescaped value (g_key_file_get_string).
func (f *File) String(groupName, key string) (string, error) {
	raw, err := f.Value(groupName, key)
	if err != nil {
		return "", err
	}
	if !utf8.ValidString(raw) {
		return "", &ValueError{groupName, key, "value is not UTF-8"}
	}
	s, _, err := unescape(raw, false)
	if err != nil {
		return "", &ValueError{groupName, key, err.Error()}
	}
	return s, nil
}

// StringList returns the value split into a list (g_key_file_get_string_list).
// A trailing separator does not add an empty item; "a;;b" has an empty item.
func (f *File) StringList(groupName, key string) ([]string, error) {
	raw, err := f.Value(groupName, key)
	if err != nil {
		return nil, err
	}
	if !utf8.ValidString(raw) {
		return nil, &ValueError{groupName, key, "value is not UTF-8"}
	}
	_, items, err := unescape(raw, true)
	if err != nil {
		return nil, &ValueError{groupName, key, err.Error()}
	}
	return items, nil
}

// LocaleString returns key[locale] for the first of the given languages that
// has a translation, else the untranslated key (g_key_file_get_locale_string
// with a list such as LanguageNames or LocaleVariants returns).
func (f *File) LocaleString(groupName, key string, languages []string) (string, error) {
	for _, lang := range languages {
		if s, err := f.String(groupName, key+"["+lang+"]"); err == nil {
			return s, nil
		}
	}
	return f.String(groupName, key)
}

// SetValue sets a raw value (g_key_file_set_value): an existing key is
// changed in place; a new key goes after the group's last key; a new group
// is appended at the end of the file.
func (f *File) SetValue(groupName, key, value string) error {
	if !IsGroupName(groupName) {
		return fmt.Errorf("invalid group name %q", groupName)
	}
	if !IsKeyName(key) {
		return fmt.Errorf("invalid key name %q", key)
	}
	if strings.ContainsAny(value, "\n\r") {
		return fmt.Errorf("raw value for %s contains a line break", key)
	}
	g := f.byName[groupName]
	if g == nil {
		g = f.addGroup(groupName)
	} else if l := g.lookup[key]; l != nil {
		l.value = value
		l.text = key + "=" + value
		return nil
	}
	f.addKey(g, key, value)
	return nil
}

// SetString escapes and sets a value (g_key_file_set_string).
func (f *File) SetString(groupName, key, s string) error {
	return f.SetValue(groupName, key, Escape(s, false))
}

// SetStringList sets a list, each item escaped and followed by ';'
// (g_key_file_set_string_list).
func (f *File) SetStringList(groupName, key string, list []string) error {
	return f.SetValue(groupName, key, JoinList(list))
}

// RemoveKey removes a key (g_key_file_remove_key). If the key was repeated
// only the effective (last) line goes, exactly as in GLib.
func (f *File) RemoveKey(groupName, key string) error {
	g := f.byName[groupName]
	if g == nil {
		return fmt.Errorf("%w: %s", ErrGroupNotFound, groupName)
	}
	l := g.lookup[key]
	if l == nil {
		return fmt.Errorf("%w: [%s] %s", ErrKeyNotFound, groupName, key)
	}
	delete(g.lookup, key)
	f.removeLines(func(x *line) bool { return x == l })
	return nil
}

// RemoveGroup removes a group with all its lines, including the comments
// and blank lines that follow its keys (g_key_file_remove_group: GLib
// attaches those to the group they follow).
func (f *File) RemoveGroup(groupName string) error {
	g := f.byName[groupName]
	if g == nil {
		return fmt.Errorf("%w: %s", ErrGroupNotFound, groupName)
	}
	f.removeLines(func(x *line) bool { return x.group == g })
	delete(f.byName, groupName)
	for i, x := range f.groups {
		if x == g {
			f.groups = append(f.groups[:i], f.groups[i+1:]...)
			break
		}
	}
	return nil
}

func (f *File) removeLines(drop func(*line) bool) {
	kept := f.lines[:0]
	for _, l := range f.lines {
		if !drop(l) {
			kept = append(kept, l)
		}
	}
	for i := len(kept); i < len(f.lines); i++ {
		f.lines[i] = nil
	}
	f.lines = kept
}

// insertAt inserts l before index i, making sure the line before it ends.
func (f *File) insertAt(i int, l *line) {
	if i > 0 && f.lines[i-1].eol == "" {
		f.lines[i-1].eol = "\n"
	}
	f.lines = append(f.lines, nil)
	copy(f.lines[i+1:], f.lines[i:])
	f.lines[i] = l
}

// addGroup is g_key_file_add_group (created = TRUE): the group goes at the
// end; when the previous group ends with a key (or is empty) a blank line is
// added to it first so groups stay separated.
func (f *File) addGroup(name string) *group {
	if n := len(f.groups); n > 0 {
		prev := f.groups[n-1]
		var last *line
		for i := len(f.lines) - 1; i >= 0; i-- {
			if f.lines[i].group == prev && f.lines[i].kind != kindHeader {
				last = f.lines[i]
				break
			}
		}
		if last == nil || last.kind == kindPair {
			f.insertAt(len(f.lines), &line{kind: kindComment, text: "", eol: "\n", group: prev})
		}
	}
	g := &group{name: name, lookup: map[string]*line{}}
	h := &line{kind: kindHeader, text: "[" + name + "]", eol: "\n", group: g}
	g.header = h
	f.insertAt(len(f.lines), h)
	f.groups = append(f.groups, g)
	f.byName[name] = g
	return g
}

// addKey is g_key_file_add_key: after the group's last key, before the
// comments and blank lines that trail it; right after the header when the
// group has no keys.
func (f *File) addKey(g *group, key, value string) {
	pos := -1
	for i, l := range f.lines {
		if l.group == g && l.kind == kindPair {
			pos = i + 1
		}
	}
	if pos < 0 {
		for i, l := range f.lines {
			if l == g.header {
				pos = i + 1
				break
			}
		}
	}
	l := &line{kind: kindPair, text: key + "=" + value, eol: "\n", group: g, key: key, value: value}
	f.insertAt(pos, l)
	g.lookup[key] = l
}

// Escape is g_key_file_parse_string_as_value: \n \r \\ always, leading
// blanks as \s and \t, and with list=true ';' as "\;" (blanks right after
// an escaped ';' count as leading again, as in GLib).
func Escape(s string, list bool) string {
	var b strings.Builder
	leading := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ' ':
			if leading {
				b.WriteString(`\s`)
			} else {
				b.WriteByte(c)
			}
		case '\t':
			if leading {
				b.WriteString(`\t`)
			} else {
				b.WriteByte(c)
			}
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\\':
			b.WriteString(`\\`)
			leading = false
		default:
			if list && c == ListSeparator {
				b.WriteString(`\;`)
				leading = true
			} else {
				b.WriteByte(c)
				leading = false
			}
		}
	}
	return b.String()
}

// JoinList escapes each item and appends ';' after each one, the way
// g_key_file_set_string_list does.
func JoinList(items []string) string {
	var b strings.Builder
	for _, it := range items {
		b.WriteString(Escape(it, true))
		b.WriteByte(ListSeparator)
	}
	return b.String()
}

// Unescape is the inverse of Escape for a single value
// (g_key_file_parse_value_as_string without list splitting).
func Unescape(raw string) (string, error) {
	s, _, err := unescape(raw, false)
	return s, err
}

// SplitList splits and unescapes a raw list value.
func SplitList(raw string) ([]string, error) {
	_, items, err := unescape(raw, true)
	return items, err
}

// unescape is g_key_file_parse_value_as_string. With list=true it also
// returns the pieces split at unescaped separators; "\;" is only valid then.
func unescape(raw string, list bool) (string, []string, error) {
	if i := strings.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	var whole, piece strings.Builder
	var pieces []string
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' {
			i++
			if i >= len(raw) {
				return "", nil, errors.New("escape character at end of line")
			}
			var r byte
			switch raw[i] {
			case 's':
				r = ' '
			case 'n':
				r = '\n'
			case 't':
				r = '\t'
			case 'r':
				r = '\r'
			case '\\':
				r = '\\'
			default:
				if list && raw[i] == ListSeparator {
					r = ListSeparator
				} else {
					return "", nil, fmt.Errorf("invalid escape sequence \\%c", raw[i])
				}
			}
			whole.WriteByte(r)
			piece.WriteByte(r)
			continue
		}
		whole.WriteByte(c)
		if list && c == ListSeparator {
			pieces = append(pieces, piece.String())
			piece.Reset()
			continue
		}
		piece.WriteByte(c)
	}
	if list && piece.Len() > 0 {
		pieces = append(pieces, piece.String())
	}
	return whole.String(), pieces, nil
}
