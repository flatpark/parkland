package portal

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestInterpret(t *testing.T) {
	bg, _ := Lookup("background")
	loc, _ := Lookup("location")
	for _, c := range []struct {
		p    Portal
		raw  []string
		want string
		acc  string
	}{
		{bg, nil, Unset, ""},
		{bg, []string{"yes"}, Yes, ""},
		{bg, []string{"no"}, No, ""},
		{bg, []string{"ask"}, Ask, ""},
		{bg, []string{"YES"}, Unset, ""},       // strcmp: ignored
		{bg, []string{"yes", "no"}, Unset, ""}, // not one string: ignored
		{bg, []string{}, Unset, ""},
		{loc, nil, Unset, ""},
		{loc, []string{"EXACT", "0"}, Yes, "EXACT"},
		{loc, []string{"CITY", "1234"}, Yes, "CITY"},
		{loc, []string{"NONE", "0"}, No, "NONE"},
		{loc, []string{"bogus", "0"}, No, "bogus"}, // unknown level reads as NONE
		{loc, []string{"EXACT"}, Unset, ""},        // "Wrong permission format": asks
	} {
		st := c.p.Interpret(c.raw)
		if st.Value != c.want || st.Accuracy != c.acc {
			t.Errorf("%s %q: got %q/%q, want %q/%q", c.p.ID, c.raw, st.Value, st.Accuracy, c.want, c.acc)
		}
	}
}

func TestPortalsTable(t *testing.T) {
	// The tables and ids of xdg-desktop-portal shared/xdp-types.h (and the
	// Device portal's, removed in 1.19.0).
	want := map[string][2]string{
		"background":    {"background", "background"},
		"notifications": {"notifications", "notification"},
		"microphone":    {"devices", "microphone"},
		"speakers":      {"devices", "speakers"},
		"camera":        {"devices", "camera"},
		"location":      {"location", "location"},
	}
	if len(Portals) != len(want) {
		t.Fatalf("%d portals, want %d", len(Portals), len(want))
	}
	for _, p := range Portals {
		if w := want[p.ID]; w != [2]string{p.Table, p.Entry} {
			t.Errorf("%s: %s/%s, want %v", p.ID, p.Table, p.Entry, w)
		}
		if p.Label.En == "" || p.Label.Zh == "" || p.Unset.En == "" || p.Unset.Zh == "" || p.Description.Zh == "" {
			t.Errorf("%s: missing text", p.ID)
		}
	}
}

func TestFakeStore(t *testing.T) {
	addr := privateBus(t)
	f := serveFake(t, addr, 2)
	// Seeded entries of other apps must survive every change.
	f.tables["devices"] = map[string]fakeEntry{"camera": {perms: map[string][]string{
		"org.other.App": {"yes"}, "": {"yes"}}}}
	f.tables["location"] = map[string]fakeEntry{"location": {perms: map[string][]string{
		"org.example.App": {"CITY", "777"}}}}

	s, err := Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Version() != 2 {
		t.Errorf("version %d, want 2", s.Version())
	}
	const app = "org.example.App"
	got, err := s.States(app)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{Unset, Unset, Unset, Unset, Unset, Yes}
	for i, st := range got {
		if st.Value != want[i] {
			t.Errorf("initial %s = %q, want %q", st.Portal, st.Value, want[i])
		}
	}

	steps := []struct {
		portal, value string
		table, id     string
		stored        []string // nil: no entry for the app
	}{
		{"background", Yes, "background", "background", []string{"yes"}},
		{"background", No, "background", "background", []string{"no"}},
		{"notifications", No, "notifications", "notification", []string{"no"}},
		{"camera", Yes, "devices", "camera", []string{"yes"}},
		{"microphone", Ask, "devices", "microphone", []string{"ask"}},
		{"speakers", No, "devices", "speakers", []string{"no"}},
		{"location", No, "location", "location", []string{"NONE", "777"}}, // timestamp kept
		{"location", Yes, "location", "location", []string{"EXACT", "777"}},
		{"camera", Unset, "devices", "camera", nil},
		{"camera", Unset, "devices", "camera", nil}, // already unset: nothing to do
		{"background", Unset, "background", "background", nil},
	}
	for _, st := range steps {
		if err := s.Set(app, st.portal, st.value); err != nil {
			t.Fatalf("Set %s=%q: %v", st.portal, st.value, err)
		}
		v, ok := f.get(st.table, st.id, app)
		if st.stored == nil && ok || st.stored != nil && !reflect.DeepEqual(v, st.stored) {
			t.Errorf("after %s=%q: stored %q (present %v), want %q", st.portal, st.value, v, ok, st.stored)
		}
		states, err := s.States(app)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range states {
			if x.Portal == st.portal && x.Value != st.value {
				t.Errorf("after %s=%q: reads back %q", st.portal, st.value, x.Value)
			}
		}
	}
	if v, _ := f.get("devices", "camera", "org.other.App"); !reflect.DeepEqual(v, []string{"yes"}) {
		t.Errorf("another app's camera entry changed: %q", v)
	}
	if v, _ := f.get("devices", "camera", ""); !reflect.DeepEqual(v, []string{"yes"}) {
		t.Errorf("the host's camera entry changed: %q", v)
	}
	if err := s.Set(app, "location", Ask); err == nil {
		t.Error("location accepted ask")
	}
	if err := s.Set(app, "nope", Yes); err == nil {
		t.Error("unknown portal accepted")
	}
	if err := s.Set("", "camera", Yes); err == nil {
		t.Error("empty app id accepted")
	}
}

func TestFakeStoreVersion1(t *testing.T) {
	addr := privateBus(t)
	f := serveFake(t, addr, 1)
	f.tables["devices"] = map[string]fakeEntry{"camera": {perms: map[string][]string{
		"org.other.App": {"no"}, "org.example.App": {"yes"}}}}
	s, err := Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Set("org.example.App", "camera", Unset); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.get("devices", "camera", "org.example.App"); ok {
		t.Error("entry not removed through Set")
	}
	if v, _ := f.get("devices", "camera", "org.other.App"); !reflect.DeepEqual(v, []string{"no"}) {
		t.Errorf("other app's entry: %q", v)
	}
	for _, c := range f.calls {
		if len(c) > 16 && c[:16] == "DeletePermission" {
			t.Errorf("called %s on a version 1 store", c)
		}
	}
}

func TestNoStore(t *testing.T) {
	addr := privateBus(t)
	s, err := Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.States("org.example.App"); err == nil {
		t.Error("no error without a permission store on the bus")
	}
}

// TestRealStore runs the same operations against the system's
// xdg-permission-store, on the private bus with its database in a
// temporary directory, and checks the result with its own Lookup.
func TestRealStore(t *testing.T) {
	addr := privateBus(t)
	data := realStore(t, addr)
	s, err := Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const app = "org.example.App"
	for _, p := range Portals {
		for _, v := range []string{Yes, No, Unset} {
			if err := s.Set(app, p.ID, v); err != nil {
				t.Fatalf("%s=%q: %v", p.ID, v, err)
			}
			states, err := s.States(app)
			if err != nil {
				t.Fatal(err)
			}
			for _, st := range states {
				if st.Portal == p.ID && st.Value != v {
					t.Errorf("%s=%q reads back %q (%q)", p.ID, v, st.Value, st.Raw)
				}
			}
		}
		if err := s.Set(app, p.ID, Yes); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Set("org.other.App", "camera", No); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(app, "camera", Unset); err != nil {
		t.Fatal(err)
	}
	perms, _, err := s.Lookup("devices", "camera")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(perms, map[string][]string{"org.other.App": {"no"}}) {
		t.Errorf("devices/camera = %v", perms)
	}
	// The database went to the temporary data directory.
	if _, err := os.Stat(filepath.Join(data, "flatpak", "db", "devices")); err != nil {
		t.Errorf("no database in the temporary directory: %v", err)
	}
}
