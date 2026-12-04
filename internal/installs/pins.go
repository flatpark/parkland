package installs

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/flatpark/parkland/internal/keyfile"
)

// Pins are an installation's pinned patterns (flatpak-pin(1)): runtimes
// they match are never "unused", so `flatpak uninstall --unused` keeps
// them. flatpak pins a runtime installed explicitly (not pulled as a
// dependency) with its full ref; `flatpak pin PATTERN` adds a glob. The
// patterns are the "xa.pinned" key of the repo's config, ";"-separated
// (flatpak_dir_get_config_patterns).
type Pins struct {
	Patterns []string
	res      []*regexp.Regexp // nil for a pattern flatpak cannot use
}

// NewPins compiles patterns as flatpak does (flatpak_dir_get_pin_regexp):
// empty and repeated ones are dropped, invalid ones never match.
func NewPins(patterns []string) *Pins {
	p := &Pins{Patterns: []string{}}
	seen := map[string]bool{}
	for _, pat := range patterns {
		if pat == "" || seen[pat] {
			continue
		}
		seen[pat] = true
		p.Patterns = append(p.Patterns, pat)
		var re *regexp.Regexp
		if s, err := PinRegexp(pat); err == nil {
			re = regexp.MustCompile("^(?:" + s + ")$")
		}
		p.res = append(p.res, re)
	}
	return p
}

// Match lists the patterns that pin ref ("runtime/<id>/<arch>/<branch>").
func (p *Pins) Match(ref string) []string {
	var out []string
	for i, re := range p.res {
		if re != nil && re.MatchString(ref) {
			out = append(out, p.Patterns[i])
		}
	}
	return out
}

// PinRegexp is flatpak_filter_glob_to_regexp with runtime_only: an
// optional "runtime/" prefix ("app/" is refused), then up to three
// "/"-separated parts (id, arch, branch); "*" matches any run of
// [.-_a-zA-Z0-9], an empty or missing part matches anything.
func PinRegexp(glob string) (string, error) {
	var b strings.Builder
	switch {
	case strings.HasPrefix(glob, "app/"):
		return "", errors.New("glob can't match apps")
	case strings.HasPrefix(glob, "runtime/"):
		glob = strings.TrimPrefix(glob, "runtime/")
	}
	b.WriteString("runtime/")
	if glob == "" {
		return "", errors.New("empty glob")
	}
	const any = `[.\-_a-zA-Z0-9]*`
	parts, empty := 1, true
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; {
		case c == '/':
			if empty {
				b.WriteString(any)
			}
			empty = true
			parts++
			b.WriteByte('/')
			if parts > 3 {
				return "", errors.New("too many segments in glob")
			}
		case c == '*':
			empty = false
			b.WriteString(any)
		case c == '.':
			empty = false
			b.WriteString(`\.`)
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_':
			empty = false
			b.WriteByte(c)
		default:
			return "", errors.New("invalid glob character " + string(c))
		}
	}
	// flatpak only fills an empty part when another "/" follows it; a
	// trailing "/" leaves the last part to match nothing but "".
	for ; parts < 3; parts++ {
		b.WriteString("/" + any)
	}
	return b.String(), nil
}

// ReadPins reads an installation's pinned patterns from <path>/repo/config.
// The sandbox cannot read it (Parkland does not ask for repo/config, it
// can hold remote credentials): the error says so, and the caller asks
// the host's flatpak instead (ParsePinList).
func ReadPins(installation string) (*Pins, error) {
	data, err := os.ReadFile(filepath.Join(installation, "repo", "config"))
	if err != nil {
		return nil, err
	}
	kf, err := keyfile.Parse(data)
	if err != nil {
		return nil, err
	}
	v, err := kf.Value("core", "xa.pinned")
	if err != nil {
		return NewPins(nil), nil
	}
	return NewPins(strings.Split(v, ";")), nil
}

// ParsePinList reads what `flatpak pin` prints without a terminal: one
// pattern a line, indented ("Pinned patterns:" and "No pinned patterns"
// only on a terminal, skipped all the same).
func ParsePinList(out string) *Pins {
	var pats []string
	for _, line := range strings.Split(out, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasSuffix(s, ":") || strings.HasPrefix(s, "No pinned") {
			continue
		}
		pats = append(pats, s)
	}
	return NewPins(pats)
}
