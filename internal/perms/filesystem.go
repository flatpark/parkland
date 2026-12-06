package perms

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// FsMode is FlatpakFilesystemMode.
type FsMode int

const (
	FsNone      FsMode = 0 // hidden: "!path" (revokes a lower layer's grant)
	FsReadOnly  FsMode = 1 // "path:ro"
	FsReadWrite FsMode = 2 // "path" or "path:rw"
	FsCreate    FsMode = 3 // "path:create"
)

func (m FsMode) String() string {
	switch m {
	case FsNone:
		return "none"
	case FsReadOnly:
		return "ro"
	case FsReadWrite:
		return "rw"
	case FsCreate:
		return "create"
	}
	return fmt.Sprintf("FsMode(%d)", int(m))
}

// HostReset is the internal name flatpak uses for "!host:reset".
const HostReset = "host-reset"

// specialFilesystems is flatpak_context_special_filesystems.
var specialFilesystems = []string{"home", "host", "host-etc", "host-os", HostReset, "host-root"}

// xdgUserDirPrefixes are the prefixes get_xdg_user_dir_from_string accepts
// (xdg-run only with a subdirectory).
var xdgUserDirPrefixes = []string{
	"xdg-desktop", "xdg-documents", "xdg-download", "xdg-music", "xdg-pictures",
	"xdg-public-share", "xdg-templates", "xdg-videos", "xdg-data", "xdg-cache", "xdg-config",
}

// XdgNames are the xdg-* names a filesystem permission can start with, in
// the order a completion lists them: xdgUserDirPrefixes, then "xdg-run/"
// (flatpak takes xdg-run only with a subdirectory).
func XdgNames() []string {
	return append(append([]string(nil), xdgUserDirPrefixes...), "xdg-run/")
}

// errInvalidPathChars corresponds to G_IO_ERROR_INVALID_DATA from
// flatpak_validate_path_characters: flatpak hard-fails metadata with it,
// while other filesystem errors only drop the entry.
var errInvalidPathChars = errors.New("invalid characters in path")

// validatePathCharacters is flatpak_validate_path_characters: valid UTF-8,
// and every character graphical (g_unichar_isgraph) or a space.
func validatePathCharacters(path string) error {
	for i, r := range path {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(path[i:]); size <= 1 {
				return fmt.Errorf("%w: non-UTF8 byte in path %q", errInvalidPathChars, path)
			}
		}
		if r != ' ' && !isGraph(r) {
			return fmt.Errorf("%w: non-graphical character %U in path %q", errInvalidPathChars, r, path)
		}
	}
	return nil
}

// isGraph approximates g_unichar_isgraph: not a control, format, surrogate,
// space separator or unassigned code point.
func isGraph(r rune) bool {
	if unicode.Is(unicode.Cc, r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cs, r) || unicode.Is(unicode.Zs, r) {
		return false
	}
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Zl, unicode.Zp, unicode.Co)
}

// isXdgUserDir is get_xdg_user_dir_from_string(filesystem) != FALSE.
func isXdgUserDir(fs string) bool {
	prefix, rest := fs, ""
	if i := strings.IndexByte(fs, '/'); i >= 0 {
		prefix, rest = fs[:i], strings.TrimLeft(fs[i:], "/")
	}
	for _, p := range xdgUserDirPrefixes {
		if prefix == p {
			return true
		}
	}
	return prefix == "xdg-run" && rest != ""
}

// parseFilesystemFlags is parse_filesystem_flags: unescape "\x", split the
// ":ro/:rw/:create/:reset" suffix.
func parseFilesystemFlags(filesystem string, negated bool) (string, FsMode, error) {
	var s strings.Builder
	p := 0
	for p < len(filesystem) && filesystem[p] != ':' {
		if filesystem[p] == '\\' {
			p++
			if p < len(filesystem) {
				s.WriteByte(filesystem[p])
				p++
			}
		} else {
			s.WriteByte(filesystem[p])
			p++
		}
	}
	name := s.String()
	mode := FsReadWrite
	if negated {
		mode = FsNone
	}
	reset := false
	if name == HostReset {
		reset = true
		if !negated {
			return "", 0, fmt.Errorf("filesystem token %q is only applicable for --nofilesystem", name)
		}
		if p < len(filesystem) {
			return "", 0, fmt.Errorf("filesystem token %q cannot be used with a suffix", name)
		}
	}
	if p < len(filesystem) && filesystem[p] == ':' {
		suffix := filesystem[p+1:]
		switch suffix {
		case "ro":
			mode = FsReadOnly
		case "rw":
			mode = FsReadWrite
		case "create":
			mode = FsCreate
		case "reset":
			reset = true
		default:
			// flatpak: g_warning ("Unexpected filesystem suffix %s, ignoring")
		}
		if negated && mode != FsNone {
			// flatpak warns that the suffix does not apply to --nofilesystem.
			mode = FsNone
		}
		if reset {
			if !negated {
				return "", 0, fmt.Errorf("filesystem suffix %q only applies to --nofilesystem", suffix)
			}
			if name != "host" {
				return "", 0, fmt.Errorf("filesystem suffix %q can only be applied to --nofilesystem=host", suffix)
			}
			name += "-reset"
		}
	}
	return name, mode, nil
}

// ParseFilesystem is flatpak_context_parse_filesystem: the canonical
// location for a --filesystem/--nofilesystem value or a metadata entry
// (without the leading "!"), and its mode.
func ParseFilesystem(value string, negated bool) (string, FsMode, error) {
	if err := validatePathCharacters(value); err != nil {
		return "", 0, err
	}
	fs, mode, err := parseFilesystemFlags(value, negated)
	if err != nil {
		return "", 0, err
	}
	if strings.HasSuffix(fs, "/..") || strings.Contains(fs, "/../") {
		return "", 0, fmt.Errorf("filesystem location %q contains \"..\"", fs)
	}
	if strings.IndexByte(fs, '/') >= 0 {
		b := []byte(fs)
		// Convert "//" and "/./" to "/".
		for i := 0; i < len(b); i++ {
			if b[i] != '/' {
				continue
			}
			for {
				if i+1 < len(b) && b[i+1] == '/' {
					b = append(b[:i+1], b[i+2:]...)
				} else if i+2 < len(b) && b[i+1] == '.' && b[i+2] == '/' {
					b = append(b[:i+1], b[i+3:]...)
				} else {
					break
				}
			}
		}
		// Eliminate trailing "/." or "/".
		for {
			slash := strings.LastIndexByte(string(b), '/')
			if slash < 0 {
				break
			}
			if (slash != 0 && slash == len(b)-1) || (slash+2 == len(b) && b[slash+1] == '.') {
				b = b[:slash]
				continue
			}
			break
		}
		fs = string(b)
		if fs == "/" {
			return "", 0, errors.New("--filesystem=/ is not available, use --filesystem=host for a similar result")
		}
	}
	for _, sp := range specialFilesystems {
		if fs == sp {
			return fs, mode, nil
		}
	}
	if isXdgUserDir(fs) || strings.HasPrefix(fs, "~/") || strings.HasPrefix(fs, "/") {
		return fs, mode, nil
	}
	if fs == "~" {
		return "home", mode, nil
	}
	if strings.HasPrefix(fs, "home/") {
		return "~/" + fs[5:], mode, nil
	}
	return "", 0, fmt.Errorf("unknown filesystem location %s, valid locations are: host, host-os, host-etc, host-root, home, xdg-*[/…], ~/dir, /dir", fs)
}

// UnparseFilesystem is unparse_filesystem_flags: the metadata form of a
// location and mode ("~/a\:b:ro", "!home", "!host:reset").
func UnparseFilesystem(path string, mode FsMode) string {
	var s strings.Builder
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case ':':
			s.WriteString(`\:`)
		case '\\':
			s.WriteString(`\\`)
		default:
			s.WriteByte(path[i])
		}
	}
	out := s.String()
	switch mode {
	case FsReadOnly:
		out += ":ro"
	case FsCreate:
		out += ":create"
	case FsNone:
		out = "!" + out
		if strings.HasSuffix(out, "-reset") {
			out = strings.TrimSuffix(out, "-reset") + ":reset"
		}
	}
	return out
}
