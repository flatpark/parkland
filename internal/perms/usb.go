package perms

import (
	"errors"
	"fmt"
	"strings"
)

// USB device queries ("--usb=vnd:0123+dev:4567"), a port of
// flatpak common/flatpak-usb.c (flatpak 1.15.11+).

type usbRuleType int

const (
	usbAll usbRuleType = iota
	usbClass
	usbDevice
	usbVendor
)

type usbRule struct {
	typ       usbRuleType
	id        uint16 // vendor or product
	class     uint16
	subclass  uint16
	classOnly bool
}

// USBQuery is a parsed query; String gives flatpak's canonical form, which
// is also the key flatpak stores it under.
type USBQuery struct {
	rules []usbRule
}

// String is flatpak_usb_query_print.
func (q USBQuery) String() string {
	var parts []string
	for _, r := range q.rules {
		switch r.typ {
		case usbAll:
			parts = append(parts, "all")
		case usbClass:
			if r.classOnly {
				parts = append(parts, fmt.Sprintf("cls:%02x:*", r.class))
			} else {
				parts = append(parts, fmt.Sprintf("cls:%02x:%02x", r.class, r.subclass))
			}
		case usbDevice:
			parts = append(parts, fmt.Sprintf("dev:%04x", r.id))
		case usbVendor:
			parts = append(parts, fmt.Sprintf("vnd:%04x", r.id))
		}
	}
	return strings.Join(parts, "+")
}

// validateHexUint16 is validate_hex_uint16: exactly n characters that
// strtol(…, 16) consumes completely (so leading blanks, a sign or "0x" are
// accepted, as in flatpak), with a value in 0..0xffff.
func validateHexUint16(s string, n int) (uint16, bool) {
	if len(s) != n {
		return 0, false
	}
	i := 0
	for i < len(s) && isCSpace(s[i]) {
		i++
	}
	neg := false
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		neg = s[i] == '-'
		i++
	}
	if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') && i+2 < len(s) && isHex(s[i+2]) {
		i += 2
	}
	start := i
	var v int64
	for i < len(s) && isHex(s[i]) {
		v = v*16 + int64(hexVal(s[i]))
		i++
	}
	if i == start || i != len(s) {
		return 0, false
	}
	if neg {
		v = -v
	}
	if v < 0 || v > 0xffff {
		return 0, false
	}
	return uint16(v), true
}

func isCSpace(c byte) bool { return c == ' ' || (c >= '\t' && c <= '\r') }
func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return int(c-'A') + 10
}

// parseUSBRule is flatpak_usb_parse_usb_rule.
func parseUSBRule(data string) (usbRule, error) {
	split := strings.Split(data, ":")
	if len(split) > 3 {
		return usbRule{}, errors.New("USB device queries must be in the form TYPE:DATA")
	}
	var r usbRule
	switch split[0] {
	case "all":
		if len(split) != 1 {
			return r, errors.New("USB device query 'all' must not have data")
		}
		r.typ = usbAll
	case "cls":
		if len(split) < 3 {
			return r, errors.New("USB query rule 'cls' must be in the form CLASS:SUBCLASS or CLASS:*")
		}
		c, ok := validateHexUint16(split[1], 2)
		if !ok {
			return r, errors.New("invalid USB class")
		}
		r.class = c
		if split[2] == "*" {
			r.classOnly = true
		} else if sc, ok := validateHexUint16(split[2], 2); ok {
			r.subclass = sc
		} else {
			return r, errors.New("invalid USB subclass")
		}
		r.typ = usbClass
	case "dev", "vnd":
		what := "product"
		if split[0] == "vnd" {
			what = "vendor"
		}
		msg := fmt.Errorf("USB query rule '%s' must have a valid 4-digit hexadecimal %s id", split[0], what)
		if len(split) != 2 {
			return r, msg
		}
		id, ok := validateHexUint16(split[1], 4)
		if !ok {
			return r, msg
		}
		r.id = id
		r.typ = usbDevice
		if split[0] == "vnd" {
			r.typ = usbVendor
		}
	default:
		return r, fmt.Errorf("unknown USB query rule %s", split[0])
	}
	return r, nil
}

// ParseUSBQuery is flatpak_usb_parse_usb: rules joined with '+', each type
// at most once, "all" alone, "dev" only together with "vnd".
func ParseUSBQuery(data string) (USBQuery, error) {
	var q USBQuery
	if data == "" {
		return q, errors.New("empty USB query")
	}
	seen := map[usbRuleType]bool{}
	for _, part := range strings.Split(data, "+") {
		r, err := parseUSBRule(part)
		if err != nil {
			return q, err
		}
		q.rules = append(q.rules, r)
	}
	for _, r := range q.rules {
		if seen[r.typ] {
			return q, errors.New("multiple USB query rules of the same type is not supported")
		}
		seen[r.typ] = true
	}
	if seen[usbAll] && len(seen) > 1 {
		return q, errors.New("'all' must not contain extra query rules")
	}
	if seen[usbDevice] && !seen[usbVendor] {
		return q, errors.New("USB queries with 'dev' must also specify vendors")
	}
	return q, nil
}

// parseUSBList is flatpak_usb_parse_usb_list (--usb-list): one or more
// lines of ';'-separated queries, "!" marks a hidden device, lines starting
// with '#' are skipped and invalid queries are ignored.
func parseUSBList(buffer string, enumerable, hidden func(USBQuery)) {
	for _, l := range splitLinesGData(buffer) {
		if strings.HasPrefix(l, "#") {
			continue
		}
		if l == "" {
			continue
		}
		for _, item := range strings.Split(l, ";") {
			blocking := strings.HasPrefix(item, "!")
			item = strings.TrimPrefix(item, "!")
			q, err := ParseUSBQuery(item)
			if err != nil {
				continue
			}
			if blocking {
				hidden(q)
			} else {
				enumerable(q)
			}
		}
	}
}

// splitLinesGData splits like g_data_input_stream_read_line (newline type
// ANY: "\n", "\r" and "\r\n" end a line).
func splitLinesGData(s string) []string {
	var out []string
	for len(s) > 0 {
		i := strings.IndexAny(s, "\r\n")
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i])
		if s[i] == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i++
		}
		s = s[i+1:]
	}
	return out
}
