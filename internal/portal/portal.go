// Package portal reads and writes the per-app portal permissions that
// xdg-desktop-portal keeps in the permission store
// (org.freedesktop.impl.portal.PermissionStore on the session bus, served by
// xdg-permission-store), for the six portals Flatseal offers: Background,
// Notifications, Microphone, Speakers, Camera and Location.
//
// Tables, ids and values follow xdg-desktop-portal (git 4bc6556,
// 2026-11-28): shared/xdp-types.h for the table and id names,
// desktop-portal/xdp-permissions.c (xdp_permissions_to_tristate) for the
// "yes"/"no"/"ask" values, and each portal's own source for what a missing
// entry means (see Portal.Unset). The permission store interface is
// data/org.freedesktop.impl.portal.PermissionStore.xml (version 2).
package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// D-Bus names of the permission store.
const (
	BusName    = "org.freedesktop.impl.portal.PermissionStore"
	ObjectPath = dbus.ObjectPath("/org/freedesktop/impl/portal/PermissionStore")
	Interface  = "org.freedesktop.impl.portal.PermissionStore"
	// ErrNotFound is the error the store answers for a missing table entry
	// (XDG_DESKTOP_PORTAL_ERROR_NOT_FOUND, shared/xdp-utils.c).
	ErrNotFound = "org.freedesktop.portal.Error.NotFound"
)

// Values of a permission, as the store keeps them for the tristate portals
// (xdp_permissions_from_tristate). Unset is no entry for the app.
const (
	Yes   = "yes"
	No    = "no"
	Ask   = "ask"
	Unset = ""
)

// Text is a string in both UI languages.
type Text struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// Portal is one permission the UI offers.
type Portal struct {
	ID    string `json:"id"`    // background, notifications, microphone, speakers, camera, location
	Table string `json:"table"` // permission store table
	Entry string `json:"entry"` // id within the table
	// Location stores "<accuracy>,<timestamp>" instead of a tristate.
	Location    bool `json:"location,omitempty"`
	Label       Text `json:"label"`
	Description Text `json:"description"`
	// Unset says what the portal does for an app with no entry.
	Unset Text `json:"unset"`
	// UnsetAllows: with no entry the portal grants access (and records
	// "yes"); otherwise it asks the user.
	UnsetAllows bool `json:"unset_allows"`
	// Obsolete: current xdg-desktop-portal no longer reads the entry.
	Obsolete bool `json:"obsolete,omitempty"`
}

var (
	unsetAllows = Text{
		"Not set: allowed the first time the app asks, and then recorded as allowed.",
		"未设置: 应用首次请求时直接允许, 并记录为允许。"}
	unsetAsks = Text{
		"Not set: you are asked the first time the app asks.",
		"未设置: 应用首次请求时询问用户。"}
	unsetDevice = Text{
		"Not set: you are asked when a sound server asks on the app's behalf. Only xdg-desktop-portal before 1.19 reads this; newer versions ignore it.",
		"未设置: 声音服务代表应用请求时询问用户。仅 1.19 之前的 xdg-desktop-portal 读取此项, 新版本已不再使用。"}
)

// Portals is the list, in display order (Flatseal's).
var Portals = []Portal{
	{ID: "background", Table: "background", Entry: "background",
		Label:       Text{"Background", "后台运行"},
		Description: Text{"Keep running when its windows are closed, and start automatically at login.", "关闭窗口后继续运行, 并可在登录时自动启动。"},
		Unset:       unsetAllows, UnsetAllows: true},
	{ID: "notifications", Table: "notifications", Entry: "notification",
		Label:       Text{"Notifications", "通知"},
		Description: Text{"Show notifications.", "显示通知。"},
		Unset:       unsetAllows, UnsetAllows: true},
	{ID: "microphone", Table: "devices", Entry: "microphone",
		Label:       Text{"Microphone", "麦克风"},
		Description: Text{"Record audio through the Device portal.", "通过 Device 门户录音。"},
		Unset:       unsetDevice, Obsolete: true},
	{ID: "speakers", Table: "devices", Entry: "speakers",
		Label:       Text{"Speakers", "扬声器"},
		Description: Text{"Play audio through the Device portal.", "通过 Device 门户播放音频。"},
		Unset:       unsetDevice, Obsolete: true},
	{ID: "camera", Table: "devices", Entry: "camera",
		Label:       Text{"Camera", "摄像头"},
		Description: Text{"Use cameras through the Camera portal.", "通过 Camera 门户使用摄像头。"},
		Unset:       unsetAsks},
	{ID: "location", Table: "location", Entry: "location", Location: true,
		Label:       Text{"Location", "位置"},
		Description: Text{"Know where this computer is, through the Location portal.", "通过 Location 门户获取本机位置。"},
		Unset:       unsetAsks},
}

// Lookup returns the portal with the given id.
func Lookup(id string) (Portal, bool) {
	for _, p := range Portals {
		if p.ID == id {
			return p, true
		}
	}
	return Portal{}, false
}

// State is one app's entry for one portal.
type State struct {
	Portal string `json:"portal"`
	// Value is Yes, No, Ask or Unset, read the way the portal reads it: an
	// entry it would ignore as malformed counts as Unset (with Raw kept).
	Value string `json:"value"`
	// Raw is the stored permission strings ("" none).
	Raw []string `json:"raw,omitempty"`
	// Accuracy is Location's stored accuracy (NONE … EXACT).
	Accuracy string `json:"accuracy,omitempty"`
}

// Interpret reads a stored entry as the portal does. Tristate portals
// accept exactly one string, "yes", "no" or "ask"
// (xdp_permissions_to_tristate, and background.c get_one_permission);
// anything else is ignored. Location wants at least two strings, the
// accuracy and a timestamp (location.c get_location_permissions); accuracy
// NONE denies, others grant up to that accuracy, an unknown name counts as
// NONE (gclue_accuracy_level_from_string).
func (p Portal) Interpret(raw []string) State {
	st := State{Portal: p.ID, Raw: raw}
	if raw == nil {
		return st
	}
	if p.Location {
		if len(raw) < 2 {
			return st
		}
		st.Accuracy = raw[0]
		if slices.Contains(accuracies[1:], raw[0]) {
			st.Value = Yes
		} else {
			st.Value = No
		}
		return st
	}
	if len(raw) == 1 && (raw[0] == Yes || raw[0] == No || raw[0] == Ask) {
		st.Value = raw[0]
	}
	return st
}

// accuracies are GClue's levels in increasing order (location.c
// accuracy_levels).
var accuracies = []string{"NONE", "COUNTRY", "CITY", "NEIGHBORHOOD", "STREET", "EXACT"}

// encode returns the permission strings to store for a value; prev is the
// app's current entry (Location keeps its timestamp).
func (p Portal) encode(value string, prev []string) ([]string, error) {
	if p.Location {
		ts := "0"
		if len(prev) >= 2 {
			ts = prev[1]
		}
		switch value {
		case Yes:
			// The accuracy the portal itself stores when the user allows
			// access (location.c handle_start).
			return []string{"EXACT", ts}, nil
		case No:
			return []string{"NONE", ts}, nil
		}
		return nil, fmt.Errorf("location: %q is not a value it stores", value)
	}
	switch value {
	case Yes, No, Ask:
		return []string{value}, nil
	}
	return nil, fmt.Errorf("%s: unknown value %q", p.ID, value)
}

// Store is a connection to the permission store.
type Store struct {
	conn    *dbus.Conn
	obj     dbus.BusObject
	version uint32
}

// Connect connects to the permission store on the bus at address, or on
// the session bus when address is empty.
func Connect(address string) (*Store, error) {
	var conn *dbus.Conn
	var err error
	if address == "" {
		conn, err = dbus.ConnectSessionBus()
	} else {
		conn, err = dbus.Connect(address)
	}
	if err != nil {
		return nil, err
	}
	s := &Store{conn: conn, obj: conn.Object(BusName, ObjectPath)}
	// Version 1 stores lack DeletePermission and GetPermission. A store
	// that does not answer at all shows up on the first call.
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	var v dbus.Variant
	if err := s.obj.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, Interface, "version").Store(&v); err == nil {
		if u, ok := v.Value().(uint32); ok {
			s.version = u
		}
	}
	return s, nil
}

// Timeout bounds every call: a store that hangs must not hang the UI.
var Timeout = 5 * time.Second

func (s *Store) call(method string, args ...any) *dbus.Call {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	return s.obj.CallWithContext(ctx, Interface+"."+method, 0, args...)
}

// Close closes the connection.
func (s *Store) Close() error { return s.conn.Close() }

// Version is the store's interface version (0 when it did not say).
func (s *Store) Version() uint32 { return s.version }

func isNotFound(err error) bool {
	var de dbus.Error
	if errors.As(err, &de) {
		return de.Name == ErrNotFound
	}
	if de, ok := err.(*dbus.Error); ok {
		return de.Name == ErrNotFound
	}
	return false
}

// Lookup returns every app's permissions of one table entry; a missing
// entry is an empty map.
func (s *Store) Lookup(table, id string) (map[string][]string, dbus.Variant, error) {
	var perms map[string][]string
	var data dbus.Variant
	err := s.call("Lookup", table, id).Store(&perms, &data)
	if isNotFound(err) {
		return map[string][]string{}, dbus.MakeVariant(byte(0)), nil
	}
	if err != nil {
		return nil, data, err
	}
	if perms == nil {
		perms = map[string][]string{}
	}
	return perms, data, nil
}

// All reads every portal's entry: portal id → app id → stored strings.
// Entries share tables (devices), so each table entry is read once.
func (s *Store) All() (map[string]map[string][]string, error) {
	out := map[string]map[string][]string{}
	for _, p := range Portals {
		perms, _, err := s.Lookup(p.Table, p.Entry)
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", p.Table, p.Entry, err)
		}
		out[p.ID] = perms
	}
	return out, nil
}

// States reads one app's state for every portal.
func (s *Store) States(appID string) ([]State, error) {
	all, err := s.All()
	if err != nil {
		return nil, err
	}
	return StatesOf(all, appID), nil
}

// StatesOf picks one app's states out of All's result.
func StatesOf(all map[string]map[string][]string, appID string) []State {
	var out []State
	for _, p := range Portals {
		raw, ok := all[p.ID][appID]
		if !ok {
			raw = nil
		}
		out = append(out, p.Interpret(raw))
	}
	return out
}

// Set stores a value for one app: Yes or No (or Ask, for tristate
// portals), or Unset to remove the app's entry so the portal falls back to
// its default (Portal.Unset). Other apps' entries are left alone.
func (s *Store) Set(appID, portalID, value string) error {
	p, ok := Lookup(portalID)
	if !ok {
		return fmt.Errorf("unknown portal %q", portalID)
	}
	if appID == "" {
		return errors.New("no app id")
	}
	perms, data, err := s.Lookup(p.Table, p.Entry)
	if err != nil {
		return err
	}
	if value == Unset {
		if _, ok := perms[appID]; !ok {
			return nil
		}
		if s.version >= 2 {
			err := s.call("DeletePermission", p.Table, p.Entry, appID).Err
			if isNotFound(err) {
				return nil
			}
			return err
		}
		// Version 1: write the entry back without the app, keeping the
		// other apps and the entry's data.
		delete(perms, appID)
		return s.call("Set", p.Table, true, p.Entry, perms, data).Err
	}
	vals, err := p.encode(value, perms[appID])
	if err != nil {
		return err
	}
	return s.call("SetPermission", p.Table, true, p.Entry, appID, vals).Err
}

// Describe is a short text for logs: "camera=yes".
func (st State) Describe() string {
	v := st.Value
	if v == "" {
		v = "unset"
	}
	if st.Accuracy != "" {
		v += "(" + strings.ToLower(st.Accuracy) + ")"
	}
	return st.Portal + "=" + v
}
