// Package perms is the Flatpak permission model: a catalogue of the
// permissions the UI offers, reading a manifest's metadata plus the system
// and user overrides into an effective permission set with per-entry
// provenance, and writing user overrides.
//
// The core is a port of FlatpakContext from flatpak common/flatpak-context.c
// (flatpak 1.18.6, the version this machine runs). Function names in
// comments refer to that file unless stated otherwise. Parts of a context
// that flatpak serialises by iterating a GHashTable are kept in a
// ghash.Table so files come out in flatpak's order, byte for byte.
package perms

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/flatpark/parkland/internal/ghash"
	"github.com/flatpark/parkland/internal/keyfile"
)

// Metadata section (key file group) and key names
// (flatpak common/flatpak-metadata-private.h).
const (
	SectionContext      = "Context"
	SectionSessionBus   = "Session Bus Policy"
	SectionSystemBus    = "System Bus Policy"
	SectionA11yBus      = "Accessibility Bus Policy"
	SectionEnvironment  = "Environment"
	SectionUSB          = "USB Devices"
	SectionPolicyPrefix = "Policy "
	KeyShared           = "shared"
	KeySockets          = "sockets"
	KeyDevices          = "devices"
	KeyFeatures         = "features"
	KeyFilesystems      = "filesystems"
	KeyPersistent       = "persistent"
	KeyUnsetEnv         = "unset-environment"
	KeyUSBEnumerable    = "enumerable-devices"
	KeyUSBHidden        = "hidden-devices"
)

// Names flatpak 1.18.6 accepts on the command line (flatpak_context_shares,
// _sockets, _devices, _features). Metadata may contain others; those are
// kept as they are.
var (
	ShareNames   = []string{"network", "ipc"}
	SocketNames  = []string{"x11", "wayland", "pulseaudio", "session-bus", "system-bus", "fallback-x11", "ssh-auth", "pcsc", "cups", "gpg-agent", "inherit-wayland-socket"}
	DeviceNames  = []string{"dri", "all", "kvm", "shm", "input", "usb"}
	FeatureNames = []string{"devel", "multiarch", "bluetooth", "canbus", "per-app-dev-shm"}
)

// EnvValue is an [Environment] entry; Unset means --unset-env.
type EnvValue struct {
	Value string
	Unset bool
}

// Context is FlatpakContext.
type Context struct {
	Shares   PermTable
	Sockets  PermTable
	Devices  PermTable
	Features PermTable

	Env         *ghash.Table[EnvValue]
	Persistent  *ghash.Table[struct{}]
	Filesystems *ghash.Table[FsMode]
	SessionBus  *ghash.Table[Policy]
	SystemBus   *ghash.Table[Policy]
	A11yBus     *ghash.Table[Policy]
	// GenericPolicy maps "subsystem.key" to values; "!v" removes v
	// ([Policy subsystem] groups, --add-policy/--remove-policy).
	GenericPolicy *ghash.Table[[]string]
	USBEnumerable *ghash.Table[USBQuery]
	USBHidden     *ghash.Table[USBQuery]
}

// NewContext is flatpak_context_new.
func NewContext() *Context {
	return &Context{
		Shares:        PermTable{},
		Sockets:       PermTable{},
		Devices:       PermTable{},
		Features:      PermTable{},
		Env:           ghash.New[EnvValue](),
		Persistent:    ghash.New[struct{}](),
		Filesystems:   ghash.New[FsMode](),
		SessionBus:    ghash.New[Policy](),
		SystemBus:     ghash.New[Policy](),
		A11yBus:       ghash.New[Policy](),
		GenericPolicy: ghash.New[[]string](),
		USBEnumerable: ghash.New[USBQuery](),
		USBHidden:     ghash.New[USBQuery](),
	}
}

// Clone returns a deep copy with identical hash table layouts.
func (c *Context) Clone() *Context {
	n := &Context{
		Shares:        c.Shares.clone(),
		Sockets:       c.Sockets.clone(),
		Devices:       c.Devices.clone(),
		Features:      c.Features.clone(),
		Env:           c.Env.Clone(),
		Persistent:    c.Persistent.Clone(),
		Filesystems:   c.Filesystems.Clone(),
		SessionBus:    c.SessionBus.Clone(),
		SystemBus:     c.SystemBus.Clone(),
		A11yBus:       c.A11yBus.Clone(),
		GenericPolicy: c.GenericPolicy.Clone(),
		USBEnumerable: c.USBEnumerable.Clone(),
		USBHidden:     c.USBHidden.Clone(),
	}
	n.GenericPolicy.Each(func(k string, v []string) { n.GenericPolicy.Insert(k, append([]string(nil), v...)) })
	return n
}

// takeFilesystem is flatpak_context_take_filesystem: host-reset also
// records host as hidden.
func (c *Context) takeFilesystem(fs string, mode FsMode) {
	if fs == HostReset {
		c.Filesystems.Insert("host", FsNone)
	}
	c.Filesystems.Insert(fs, mode)
}

// applyGenericPolicy is flatpak_context_apply_generic_policy: drop any
// earlier "v"/"!v" for the same value, then append.
func (c *Context) applyGenericPolicy(key, value string) {
	old, _ := c.GenericPolicy.Lookup(key)
	var next []string
	for _, o := range old {
		if strings.TrimPrefix(o, "!") != strings.TrimPrefix(value, "!") {
			next = append(next, o)
		}
	}
	next = append(next, value)
	c.GenericPolicy.Insert(key, next)
}

func (c *Context) addUSB(q USBQuery)   { c.USBEnumerable.Insert(q.String(), q) }
func (c *Context) addNoUSB(q USBQuery) { c.USBHidden.Insert(q.String(), q) }

// Merge is flatpak_context_merge: layer other on top of c.
func (c *Context) Merge(other *Context) {
	c.Shares.merge(other.Shares)
	c.Sockets.merge(other.Sockets)
	c.Devices.merge(other.Devices)
	c.Features.merge(other.Features)

	other.Env.Each(func(k string, v EnvValue) { c.Env.Insert(k, v) })
	other.Persistent.Each(func(k string, v struct{}) { c.Persistent.Insert(k, v) })

	// host:reset first: it discards everything the lower layer had.
	if other.Filesystems.Contains(HostReset) {
		c.Filesystems.RemoveAll()
	}
	other.Filesystems.Each(func(k string, v FsMode) { c.Filesystems.Insert(k, v) })

	other.SessionBus.Each(func(k string, v Policy) { c.SessionBus.Insert(k, v) })
	other.SystemBus.Each(func(k string, v Policy) { c.SystemBus.Insert(k, v) })
	other.A11yBus.Each(func(k string, v Policy) { c.A11yBus.Insert(k, v) })

	other.GenericPolicy.Each(func(k string, vs []string) {
		for _, v := range vs {
			c.applyGenericPolicy(k, v)
		}
	})

	other.USBEnumerable.Each(func(_ string, q USBQuery) { c.addUSB(q) })
	other.USBHidden.Each(func(_ string, q USBQuery) { c.addNoUSB(q) })
}

// LoadMetadata is flatpak_context_load_metadata: merge the permission
// groups of a metadata or override key file into c (a merge, not a
// replace). Errors are the ones flatpak fails on; entries flatpak silently
// skips (unknown filesystem locations, unknown bus policies) are skipped.
func (c *Context) LoadMetadata(kf *keyfile.File) error {
	permKeys := []struct {
		key string
		t   PermTable
	}{{KeyShared, c.Shares}, {KeySockets, c.Sockets}, {KeyDevices, c.Devices}, {KeyFeatures, c.Features}}
	for _, pk := range permKeys {
		if !kf.HasKey(SectionContext, pk.key) {
			continue
		}
		list, err := kf.StringList(SectionContext, pk.key)
		if err != nil {
			return err
		}
		if err := pk.t.fromStrv(list); err != nil {
			return err
		}
	}

	if kf.HasKey(SectionContext, KeyFilesystems) {
		list, err := kf.StringList(SectionContext, KeyFilesystems)
		if err != nil {
			return err
		}
		for _, entry := range list {
			negated := strings.HasPrefix(entry, "!")
			fs, mode, err := ParseFilesystem(strings.TrimPrefix(entry, "!"), negated)
			if err != nil {
				if errors.Is(err, errInvalidPathChars) {
					return err
				}
				continue // g_info ("Unknown filesystem type %s")
			}
			c.takeFilesystem(fs, mode)
		}
	}

	if kf.HasKey(SectionContext, KeyPersistent) {
		list, err := kf.StringList(SectionContext, KeyPersistent)
		if err != nil {
			return err
		}
		for _, p := range list {
			if err := validatePathCharacters(p); err != nil {
				return err
			}
			c.Persistent.Insert(p, struct{}{})
		}
	}

	busGroups := []struct {
		group string
		t     *ghash.Table[Policy]
	}{{SectionSessionBus, c.SessionBus}, {SectionSystemBus, c.SystemBus}}
	for _, bg := range busGroups {
		if !kf.HasGroup(bg.group) {
			continue
		}
		keys, _ := kf.Keys(bg.group)
		for _, k := range keys {
			value, err := kf.String(bg.group, k)
			if err := VerifyDBusName(k); err != nil {
				return err
			}
			if err != nil {
				continue
			}
			if p, err := ParsePolicy(value); err == nil {
				bg.t.Insert(k, p)
			}
		}
	}

	if kf.HasGroup(SectionEnvironment) {
		keys, _ := kf.Keys(SectionEnvironment)
		for _, k := range keys {
			v, err := kf.String(SectionEnvironment, k)
			// g_key_file_get_string returning NULL stores NULL: unset.
			c.Env.Insert(k, EnvValue{Value: v, Unset: err != nil})
		}
	}

	// unset-environment wins over [Environment] (old flatpak reads "FOO="
	// there as unset, new flatpak reads this list).
	if kf.HasKey(SectionContext, KeyUnsetEnv) {
		vars, err := kf.StringList(SectionContext, KeyUnsetEnv)
		if err != nil {
			return err
		}
		for _, v := range vars {
			c.Env.Insert(v, EnvValue{Unset: true})
		}
	}

	for _, g := range kf.Groups() {
		if !strings.HasPrefix(g, SectionPolicyPrefix) {
			continue
		}
		subsystem := strings.TrimPrefix(g, SectionPolicyPrefix)
		keys, _ := kf.Keys(g)
		for _, k := range keys {
			values, err := kf.StringList(g, k)
			if err != nil {
				continue
			}
			for _, v := range values {
				c.applyGenericPolicy(subsystem+"."+k, v)
			}
		}
	}

	usbKeys := []struct {
		key string
		add func(USBQuery)
	}{{KeyUSBEnumerable, c.addUSB}, {KeyUSBHidden, c.addNoUSB}}
	for _, uk := range usbKeys {
		if !kf.HasKey(SectionUSB, uk.key) {
			continue
		}
		values, err := kf.StringList(SectionUSB, uk.key)
		if err != nil {
			return err
		}
		for _, v := range values {
			q, err := ParseUSBQuery(v)
			if err != nil {
				return err
			}
			uk.add(q)
		}
	}
	return nil
}

// SaveMetadata is flatpak_context_save_metadata: write c into kf, replacing
// the permission keys of [Context] and the bus, environment, policy and USB
// groups, leaving everything else in kf alone. flatten drops entries that
// only revoke (what `flatpak info --show-permissions` prints).
func (c *Context) SaveMetadata(kf *keyfile.File, flatten bool) {
	setOrRemove := func(key string, list []string) {
		if len(list) > 0 {
			_ = kf.SetStringList(SectionContext, key, list)
		} else {
			_ = kf.RemoveKey(SectionContext, key)
		}
	}
	setOrRemove(KeyShared, c.Shares.toStrv(flatten))
	setOrRemove(KeySockets, c.Sockets.toStrv(flatten))
	setOrRemove(KeyDevices, c.Devices.toStrv(flatten))
	setOrRemove(KeyFeatures, c.Features.toStrv(flatten))

	if c.Filesystems.Len() > 0 {
		var list []string
		if c.Filesystems.Contains(HostReset) && !flatten {
			list = append(list, "!host:reset")
		}
		c.Filesystems.Each(func(k string, m FsMode) {
			if flatten && m == FsNone {
				return
			}
			if k == HostReset {
				return
			}
			list = append(list, UnparseFilesystem(k, m))
		})
		_ = kf.SetStringList(SectionContext, KeyFilesystems, list)
	} else {
		_ = kf.RemoveKey(SectionContext, KeyFilesystems)
	}

	if c.Persistent.Len() > 0 {
		_ = kf.SetStringList(SectionContext, KeyPersistent, c.Persistent.Keys())
	} else {
		_ = kf.RemoveKey(SectionContext, KeyPersistent)
	}

	saveBus := func(group string, t *ghash.Table[Policy]) {
		_ = kf.RemoveGroup(group)
		t.Each(func(k string, p Policy) {
			if flatten && p == PolicyNone {
				return
			}
			_ = kf.SetString(group, k, p.String())
		})
	}
	saveBus(SectionSessionBus, c.SessionBus)
	saveBus(SectionSystemBus, c.SystemBus)
	saveBus(SectionA11yBus, c.A11yBus)

	var unset []string
	_ = kf.RemoveGroup(SectionEnvironment)
	c.Env.Each(func(k string, v EnvValue) {
		if !v.Unset {
			_ = kf.SetString(SectionEnvironment, k, v.Value)
			return
		}
		// Old flatpak read "FOO=" as unset, so write both.
		_ = kf.SetString(SectionEnvironment, k, "")
		unset = append(unset, k)
	})
	if len(unset) > 0 {
		_ = kf.SetStringList(SectionContext, KeyUnsetEnv, unset)
	} else {
		_ = kf.RemoveKey(SectionContext, KeyUnsetEnv)
	}

	for _, g := range kf.Groups() {
		if strings.HasPrefix(g, SectionPolicyPrefix) {
			_ = kf.RemoveGroup(g)
		}
	}
	c.GenericPolicy.Each(func(k string, vs []string) {
		subsystem, key, _ := strings.Cut(k, ".")
		var keep []string
		for _, v := range vs {
			if !flatten || !strings.HasPrefix(v, "!") {
				keep = append(keep, v)
			}
		}
		if len(keep) > 0 {
			_ = kf.SetStringList(SectionPolicyPrefix+subsystem, key, keep)
		}
	})

	_ = kf.RemoveGroup(SectionUSB)
	if c.USBEnumerable.Len() > 0 {
		_ = kf.SetStringList(SectionUSB, KeyUSBEnumerable, c.USBEnumerable.Keys())
	}
	if c.USBHidden.Len() > 0 {
		_ = kf.SetStringList(SectionUSB, KeyUSBHidden, c.USBHidden.Keys())
	}
}

// Empty reports whether the context has no entries at all.
func (c *Context) Empty() bool {
	return len(c.Shares) == 0 && len(c.Sockets) == 0 && len(c.Devices) == 0 && len(c.Features) == 0 &&
		c.Env.Len() == 0 && c.Persistent.Len() == 0 && c.Filesystems.Len() == 0 &&
		c.SessionBus.Len() == 0 && c.SystemBus.Len() == 0 && c.A11yBus.Len() == 0 &&
		c.GenericPolicy.Len() == 0 && c.USBEnumerable.Len() == 0 && c.USBHidden.Len() == 0
}

// ParseMetadata loads a context from key file bytes.
func ParseMetadata(data []byte) (*Context, *keyfile.File, error) {
	kf, err := keyfile.Parse(data)
	if err != nil {
		return nil, nil, err
	}
	c := NewContext()
	if err := c.LoadMetadata(kf); err != nil {
		return nil, kf, err
	}
	return c, kf, nil
}

// Format is the key file `flatpak info --show-permissions` builds: the
// context saved, flattened, into an empty key file.
func (c *Context) Format() []byte {
	kf := keyfile.New()
	c.SaveMetadata(kf, true)
	return kf.Bytes()
}

// InfoText is what `flatpak info --show-permissions` prints: Format passed
// through flatpak_escape_string with FLATPAK_ESCAPE_ALLOW_NEWLINES |
// FLATPAK_ESCAPE_DO_NOT_QUOTE (common/flatpak-utils.c), which doubles
// backslashes and hex-escapes invalid UTF-8 and non-graphical characters.
func (c *Context) InfoText() []byte {
	return []byte(escapeForTerminal(string(c.Format())))
}

func escapeForTerminal(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size <= 1:
			fmt.Fprintf(&b, "\\x%02X", s[i])
		case r != '\n' && r != ' ' && !isGraph(r):
			switch {
			case r <= 0xff:
				fmt.Fprintf(&b, "\\x%02X", r)
			case r <= 0xffff:
				fmt.Fprintf(&b, "\\u%04X", r)
			default:
				fmt.Fprintf(&b, "\\U%08X", r)
			}
		case r == '\\':
			b.WriteString(`\\`)
		default:
			b.WriteString(s[i : i+size])
		}
		if size < 1 {
			size = 1
		}
		i += size
	}
	return b.String()
}
