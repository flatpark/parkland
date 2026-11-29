package perms

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// Command-line permission flags, as `flatpak override`, `flatpak run` and
// finish-args spell them: a port of context_options[] and the option_*_cb
// callbacks. Flags are applied to a context in order, like GOption does.

type flagSpec struct {
	noValue bool
	apply   func(c *Context, value string) error
}

func nameIn(name string, names []string, what string) error {
	for _, n := range names {
		if n == name {
			return nil
		}
	}
	return fmt.Errorf("unknown %s type %s, valid types are: %s", what, name, strings.Join(names, ", "))
}

// parseIfOption is parse_if_option: "NAME:CONDITION".
func parseIfOption(option, value string) (string, string, error) {
	name, cond, ok := strings.Cut(value, ":")
	if !ok {
		return "", "", fmt.Errorf("invalid syntax for %s: %s", option, value)
	}
	return name, cond, nil
}

func permFlags(arg, noarg, what string, names []string, table func(*Context) PermTable, forbidIf string) map[string]flagSpec {
	return map[string]flagSpec{
		arg: {apply: func(c *Context, v string) error {
			if err := nameIn(v, names, what); err != nil {
				return err
			}
			table(c).ensure(v).setAllowed()
			return nil
		}},
		noarg: {apply: func(c *Context, v string) error {
			if err := nameIn(v, names, what); err != nil {
				return err
			}
			table(c).ensure(v).setNotAllowed()
			return nil
		}},
		arg + "-if": {apply: func(c *Context, v string) error {
			name, cond, err := parseIfOption("--"+arg+"-if", v)
			if err != nil {
				return err
			}
			if err := nameIn(name, names, what); err != nil {
				return err
			}
			if name == forbidIf {
				return fmt.Errorf("%s can not be conditional", name)
			}
			table(c).ensure(name).setAllowedIf(cond)
			return nil
		}},
	}
}

func busFlag(t func(*Context) func(string, Policy), p Policy) flagSpec {
	return flagSpec{apply: func(c *Context, v string) error {
		if err := VerifyDBusName(v); err != nil {
			return err
		}
		t(c)(v, p)
		return nil
	}}
}

func genericPolicyFlag(option string, remove bool) flagSpec {
	return flagSpec{apply: func(c *Context, v string) error {
		key, value, ok := strings.Cut(v, "=")
		if !ok || !strings.Contains(key, ".") {
			return fmt.Errorf("--%s arguments must be in the form SUBSYSTEM.KEY=VALUE", option)
		}
		if strings.HasPrefix(value, "!") {
			return fmt.Errorf("--%s values can't start with \"!\"", option)
		}
		if remove {
			value = "!" + value
		}
		c.applyGenericPolicy(key, value)
		return nil
	}}
}

var flagSpecs = func() map[string]flagSpec {
	m := map[string]flagSpec{}
	add := func(specs map[string]flagSpec) {
		for k, v := range specs {
			m[k] = v
		}
	}
	add(permFlags("share", "unshare", "share", ShareNames, func(c *Context) PermTable { return c.Shares }, ""))
	add(permFlags("socket", "nosocket", "socket", SocketNames, func(c *Context) PermTable { return c.Sockets }, "fallback-x11"))
	add(permFlags("device", "nodevice", "device", DeviceNames, func(c *Context) PermTable { return c.Devices }, ""))
	add(permFlags("allow", "disallow", "feature", FeatureNames, func(c *Context) PermTable { return c.Features }, ""))

	m["filesystem"] = flagSpec{apply: func(c *Context, v string) error {
		fs, mode, err := ParseFilesystem(v, false)
		if err != nil {
			return err
		}
		c.takeFilesystem(fs, mode)
		return nil
	}}
	m["nofilesystem"] = flagSpec{apply: func(c *Context, v string) error {
		fs, _, err := ParseFilesystem(v, true)
		if err != nil {
			return err
		}
		c.takeFilesystem(fs, FsNone)
		return nil
	}}
	m["env"] = flagSpec{apply: func(c *Context, v string) error {
		name, value, ok := strings.Cut(v, "=")
		if !ok || name == "" {
			return fmt.Errorf("invalid env format %s", v)
		}
		c.Env.Insert(name, EnvValue{Value: value})
		return nil
	}}
	m["env-fd"] = flagSpec{apply: func(*Context, string) error {
		return errors.New("--env-fd is not supported here")
	}}
	m["unset-env"] = flagSpec{apply: func(c *Context, v string) error {
		if strings.Contains(v, "=") {
			return fmt.Errorf("environment variable name must not contain '=': %s", v)
		}
		c.Env.Insert(v, EnvValue{Unset: true})
		return nil
	}}
	session := func(c *Context) func(string, Policy) {
		return func(n string, p Policy) { c.SessionBus.Insert(n, p) }
	}
	system := func(c *Context) func(string, Policy) {
		return func(n string, p Policy) { c.SystemBus.Insert(n, p) }
	}
	a11y := func(c *Context) func(string, Policy) {
		return func(n string, p Policy) { c.A11yBus.Insert(n, p) }
	}
	m["own-name"] = busFlag(session, PolicyOwn)
	m["talk-name"] = busFlag(session, PolicyTalk)
	m["no-talk-name"] = busFlag(session, PolicyNone)
	m["system-own-name"] = busFlag(system, PolicyOwn)
	m["system-talk-name"] = busFlag(system, PolicyTalk)
	m["system-no-talk-name"] = busFlag(system, PolicyNone)
	m["a11y-own-name"] = busFlag(a11y, PolicyOwn)
	m["add-policy"] = genericPolicyFlag("add-policy", false)
	m["remove-policy"] = genericPolicyFlag("remove-policy", true)
	m["usb"] = flagSpec{apply: func(c *Context, v string) error {
		q, err := ParseUSBQuery(v)
		if err != nil {
			return err
		}
		c.addUSB(q)
		return nil
	}}
	m["nousb"] = flagSpec{apply: func(c *Context, v string) error {
		q, err := ParseUSBQuery(v)
		if err != nil {
			return err
		}
		c.addNoUSB(q)
		return nil
	}}
	m["usb-list"] = flagSpec{apply: func(c *Context, v string) error {
		parseUSBList(v, c.addUSB, c.addNoUSB)
		return nil
	}}
	m["usb-list-file"] = flagSpec{apply: func(c *Context, v string) error {
		if err := validatePathCharacters(v); err != nil {
			return err
		}
		data, err := os.ReadFile(v)
		if err != nil {
			return err
		}
		parseUSBList(string(data), c.addUSB, c.addNoUSB)
		return nil
	}}
	m["persist"] = flagSpec{apply: func(c *Context, v string) error {
		if err := validatePathCharacters(v); err != nil {
			return err
		}
		c.Persistent.Insert(v, struct{}{})
		return nil
	}}
	// Hidden and ignored, accepted for backwards compatibility.
	m["no-desktop"] = flagSpec{noValue: true, apply: func(*Context, string) error { return nil }}
	return m
}()

// FlagError is a flag flatpak would reject.
type FlagError struct {
	Flag string
	Err  error
}

func (e *FlagError) Error() string { return e.Flag + ": " + e.Err.Error() }
func (e *FlagError) Unwrap() error { return e.Err }

// ApplyFlags applies permission flags to c in order. Both "--opt=value" and
// "--opt value" are accepted, as with GOption.
func (c *Context) ApplyFlags(args ...string) error {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			return &FlagError{arg, errors.New("not a permission flag")}
		}
		name, value, hasValue := strings.Cut(arg[2:], "=")
		spec, ok := flagSpecs[name]
		if !ok {
			return &FlagError{arg, errors.New("unknown option")}
		}
		if spec.noValue {
			if hasValue {
				return &FlagError{arg, errors.New("option takes no value")}
			}
		} else if !hasValue {
			if i+1 >= len(args) {
				return &FlagError{arg, errors.New("missing argument")}
			}
			i++
			value = args[i]
		}
		if err := spec.apply(c, value); err != nil {
			return &FlagError{arg, err}
		}
	}
	return nil
}

// ParseFlags builds a context from flags (the arg_context of
// flatpak_builtin_override).
func ParseFlags(args ...string) (*Context, error) {
	c := NewContext()
	if err := c.ApplyFlags(args...); err != nil {
		return nil, err
	}
	return c, nil
}

// SplitFlags splits a "flatpak override" style string on blanks; quoting is
// not supported (no permission value needs it in practice).
func SplitFlags(s string) []string { return strings.Fields(s) }
