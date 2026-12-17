package appinfo

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/flatpark/flatpark-spawn/spawnconf"

	"github.com/flatpark/parkland/internal/perms"
	"github.com/flatpark/parkland/locales"
)

// FlatPark's keys in a metainfo's <custom> (DESIGN.md, FlatPark 的 metainfo
// 约定):
//
//	flatpark::option::<slug>                 flags, as `flatpak override` takes them
//	flatpark::option::<slug>::title[::<lang>]
//	flatpark::option::<slug>::help[::<lang>]
//	flatpark::spawn::level|forward|local|shims|note[::<lang>]
//
// Keys Parkland does not know are ignored (a newer convention).

// Option is one suggested permission.
type Option struct {
	Slug string `json:"slug"`
	// Value is the key's text; Flags are its flags, as split.
	Value string   `json:"value"`
	Flags []string `json:"flags"`
	Title Text     `json:"title"`
	Help  Text     `json:"help"`
	// Valid: the option can be offered; otherwise Error says why (shown,
	// with no switch).
	Valid bool   `json:"valid"`
	Error string `json:"error,omitempty"`
}

// SpawnHint is the packager's flatpark-spawn suggestion.
type SpawnHint struct {
	Level   string   `json:"level,omitempty"`
	Forward []string `json:"forward,omitempty"`
	Local   []string `json:"local,omitempty"`
	Shims   []string `json:"shims,omitempty"`
	Note    Text     `json:"note"`
	// Problems are values spawnconf would not take (they are left out).
	Problems []string `json:"problems,omitempty"`
}

type keyValue struct{ key, value string }

var slugRE = regexp.MustCompile(`^[a-z0-9-]+$`)

// grantFlags are the flags an option may use: those that give something.
// Taking away is Parkland's (it deletes the user override's entries).
var grantFlags = map[string]bool{
	"share": true, "socket": true, "device": true, "allow": true, "filesystem": true, "persist": true,
	"env": true, "talk-name": true, "own-name": true, "system-talk-name": true, "system-own-name": true,
	"usb": true,
}

// ParseOptionFlags checks an option's flags: each must be a flag that
// grants (no --no…, --unset-env, conditional -if flags, files) and the
// permission flag parser must take it.
func ParseOptionFlags(value string) ([]string, *perms.Context, error) {
	args := perms.SplitFlags(value)
	if len(args) == 0 {
		return nil, nil, errors.New("no flags")
	}
	for _, a := range args {
		name, _, _ := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !strings.HasPrefix(a, "--") || !strings.Contains(a, "=") {
			return args, nil, fmt.Errorf("%s: write flags as --name=value", a)
		}
		if !grantFlags[name] {
			return args, nil, fmt.Errorf("%s: only flags that grant a permission are allowed (Parkland takes them away itself)", a)
		}
	}
	c, err := perms.ParseFlags(args...)
	if err != nil {
		return args, nil, err
	}
	if len(c.Items()) == 0 {
		return args, nil, errors.New("the flags grant nothing")
	}
	return args, c, nil
}

// langOf splits an optional language suffix off a key's last parts.
func langOf(parts []string) (rest []string, lang string) {
	if len(parts) == 0 {
		return parts, ""
	}
	last := parts[len(parts)-1]
	if last != "" && (strings.Contains(last, "_") || strings.Contains(last, "-") || len(last) <= 3) &&
		last != "title" && last != "help" && last != "note" {
		return parts[:len(parts)-1], last
	}
	return parts, ""
}

func flatparkKeys(values []keyValue) ([]Option, *SpawnHint) {
	type opt struct {
		value       string
		hasValue    bool
		title, help map[string]string
		badSlug     bool
	}
	opts := map[string]*opt{}
	var order []string
	get := func(slug string) *opt {
		o, ok := opts[slug]
		if !ok {
			o = &opt{title: map[string]string{}, help: map[string]string{}}
			opts[slug] = o
			order = append(order, slug)
		}
		return o
	}
	var spawn *SpawnHint
	spawnNote := map[string]string{}
	for _, kv := range values {
		parts := strings.Split(kv.key, "::")
		if len(parts) < 3 || parts[0] != "flatpark" {
			continue
		}
		switch parts[1] {
		case "option":
			slug := parts[2]
			o := get(slug)
			o.badSlug = !slugRE.MatchString(slug)
			rest, lang := langOf(parts[3:])
			switch {
			case len(parts) == 3:
				o.value, o.hasValue = kv.value, true
			case len(rest) == 1 && rest[0] == "title":
				o.title[lang] = collapse(kv.value)
			case len(rest) == 1 && rest[0] == "help":
				o.help[lang] = collapse(kv.value)
			}
		case "spawn":
			if spawn == nil {
				spawn = &SpawnHint{}
			}
			rest, lang := langOf(parts[2:])
			if len(rest) != 1 {
				continue
			}
			v := strings.TrimSpace(kv.value)
			switch rest[0] {
			case "level":
				if _, ok := spawnconf.ParseLevel(v); ok {
					spawn.Level = v
				} else {
					spawn.Problems = append(spawn.Problems, fmt.Sprintf("level %q is not a flatpark-spawn level", v))
				}
			case "forward", "local", "shims":
				var names []string
				for _, n := range strings.Fields(v) {
					if spawnconf.ValidName(n) {
						names = append(names, n)
					} else {
						spawn.Problems = append(spawn.Problems, fmt.Sprintf("%s: %q is not a command name", rest[0], n))
					}
				}
				switch rest[0] {
				case "forward":
					spawn.Forward = names
				case "local":
					spawn.Local = names
				case "shims":
					spawn.Shims = names
				}
			case "note":
				spawnNote[lang] = collapse(v)
			}
		}
	}
	if spawn != nil {
		spawn.Note = pickText(spawnNote)
		if spawn.Level == "" && spawn.Forward == nil && spawn.Local == nil && spawn.Shims == nil &&
			spawn.Note[locales.Source] == "" && len(spawn.Problems) == 0 {
			spawn = nil
		}
	}
	var out []Option
	for _, slug := range order {
		o := opts[slug]
		op := Option{Slug: slug, Value: o.value, Title: pickText(o.title), Help: pickText(o.help)}
		if op.Title[locales.Source] == "" {
			for _, code := range locales.Codes() {
				if v := op.Title[code]; v != "" {
					op.Title[locales.Source] = v
					break
				}
			}
		}
		var err error
		switch {
		case !o.hasValue:
			err = errors.New("no flatpark::option::" + slug + " key with the flags")
		case o.badSlug:
			err = fmt.Errorf("%q: a slug is lower-case letters, digits and -", slug)
		case op.Title[locales.Source] == "":
			err = errors.New("no ::title")
		}
		args, _, ferr := ParseOptionFlags(o.value)
		op.Flags = args
		if err == nil {
			err = ferr
		}
		if op.Flags == nil {
			op.Flags = []string{}
		}
		op.Valid = err == nil
		if err != nil {
			op.Error = err.Error()
		}
		if op.Title[locales.Source] == "" {
			op.Title[locales.Source] = slug
		}
		out = append(out, op)
	}
	return out, spawn
}
