package perms

import (
	"fmt"
	"strings"
)

// Policy is FlatpakPolicy, the value in [Session Bus Policy] and
// [System Bus Policy].
type Policy int

const (
	PolicyNone Policy = iota // "none": --no-talk-name, revokes a lower layer
	PolicySee                // "see"
	PolicyTalk               // "talk": --talk-name
	PolicyOwn                // "own": --own-name
)

var policyNames = []string{"none", "see", "talk", "own"}

// String is flatpak_policy_to_string.
func (p Policy) String() string {
	if p >= PolicySee && p <= PolicyOwn {
		return policyNames[p]
	}
	return "none"
}

// ParsePolicy is flatpak_policy_from_string.
func ParsePolicy(s string) (Policy, error) {
	for i, n := range policyNames {
		if s == n {
			return Policy(i), nil
		}
	}
	return 0, fmt.Errorf("unknown policy type %s, valid types are: %s", s, strings.Join(policyNames, ", "))
}

func validBusNameChar(c byte, allowHyphen bool) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') ||
		c == '_' || (allowHyphen && c == '-')
}

func validInitialBusNameChar(c byte, allowInitialDigit, allowHyphen bool) bool {
	if allowInitialDigit {
		return validBusNameChar(c, allowHyphen)
	}
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_' || (allowHyphen && c == '-')
}

// isWellKnownBusName is g_dbus_is_name && !g_dbus_is_unique_name
// (gio/gdbusutils.c).
func isWellKnownBusName(s string) bool {
	if len(s) == 0 || len(s) > 255 || s[0] == ':' || s[0] == '.' {
		return false
	}
	if !validInitialBusNameChar(s[0], false, true) {
		return false
	}
	rest := s[1:]
	if rest == "" {
		return false
	}
	hasDot := false
	for i := 0; i < len(rest); i++ {
		if rest[i] == '.' {
			i++
			if i >= len(rest) || !validInitialBusNameChar(rest[i], false, true) {
				return false
			}
			hasDot = true
		} else if !validBusNameChar(rest[i], true) {
			return false
		}
	}
	return hasDot
}

// VerifyDBusName is flatpak_verify_dbus_name: a well-known bus name,
// optionally ending in ".*" (all names below a prefix).
func VerifyDBusName(name string) error {
	part := strings.TrimSuffix(name, ".*")
	if isWellKnownBusName(part) {
		return nil
	}
	return fmt.Errorf("invalid dbus name %s", name)
}
