package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func batchAppOf(pv *BatchPreview, id string) *BatchApp {
	for i := range pv.Apps {
		if pv.Apps[i].ID == id {
			return &pv.Apps[i]
		}
	}
	return nil
}

func skipsOf(a *BatchApp) []string {
	var out []string
	for _, s := range a.Skipped {
		out = append(out, s.Term+":"+s.Reason)
	}
	return out
}

func TestBatch(t *testing.T) {
	f := globalFixture(t)
	const plain, spawned, self = "user/org.example.Plain", "user/org.example.Spawned", "user/" + SelfID
	plainOver := f.p.paths.UserAppOverridePath("org.example.Plain")

	b := Batch{Apps: []string{plain, spawned, self}, Changes: []BatchChange{
		{Term: "share:network", Op: "deny"},
		{Term: "filesystem:other=xdg-download", Op: "deny"},
		{Term: "persistent=.plain", Op: "deny"},
		{Term: "environment=PLAIN", Op: "allow"},
		{Term: "environment=NEW", Op: "allow"},
		{Term: "share:ipc", Op: "deny"},
	}}
	pv, err := f.p.PreviewBatch(b)
	if err != nil {
		t.Fatal(err)
	}
	if pv.Changed != 1 {
		t.Errorf("changed = %d", pv.Changed)
	}
	pa := batchAppOf(pv, "org.example.Plain")
	got := []string{}
	for _, c := range pa.Changes {
		got = append(got, c.Entry+"="+c.Name+":"+c.Before+">"+c.After)
	}
	want := []string{"share:network=network:on>off", "share:ipc=ipc:on>off", "filesystem:other=xdg-download:rw>none"}
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("Plain changes %v, missing %s", got, w)
		}
	}
	if !slices.Contains(pa.Hints, "no-network") {
		t.Errorf("Plain hints %v", pa.Hints)
	}
	if s := skipsOf(pa); !slices.Contains(s, "persistent=.plain:union") || !slices.Contains(s, "environment=NEW:unsupported") || slices.Contains(s, "environment=PLAIN:unsupported") {
		t.Errorf("Plain skips %v", s)
	}
	// Spawned has neither: no change, but home still reaches ~/Downloads.
	sa := batchAppOf(pv, "org.example.Spawned")
	if len(sa.Changes) != 0 || len(sa.Still) != 1 || sa.Still[0].Via != "home" {
		t.Errorf("Spawned: %+v", sa)
	}
	// Parkland keeps what its manifest gives it.
	if s := skipsOf(batchAppOf(pv, SelfID)); !slices.Contains(s, "share:ipc:self") {
		t.Errorf("self skips %v", s)
	}
	// Only Plain has the network among all apps; ipc Parkland has too, but
	// it is chosen; xdg-download only Plain names.
	if !slices.Contains(pv.Global, "share:network") || !slices.Contains(pv.Global, "filesystem:other=xdg-download") {
		t.Errorf("global %v", pv.Global)
	}

	// An override changed after the preview stops the batch.
	b.Revisions = map[string]string{}
	for _, a := range pv.Apps {
		b.Revisions[a.Key] = a.Revision
	}
	f.fp.Override(t, false, "org.example.Plain", nil, "--socket=cups")
	if _, err := f.p.ApplyBatch(b); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if strings.Contains(f.read(t, plainOver), "network") {
		t.Fatal("written despite the conflict")
	}

	pv, _ = f.p.PreviewBatch(b)
	for _, a := range pv.Apps {
		b.Revisions[a.Key] = a.Revision
	}
	before := f.read(t, plainOver)
	if _, err := f.p.ApplyBatch(b); err != nil {
		t.Fatal(err)
	}
	perm := string(f.fp.ShowPermissions(t, false, "org.example.Plain"))
	if strings.Contains(perm, "network") || strings.Contains(perm, "ipc") || strings.Contains(perm, "xdg-download") {
		t.Errorf("flatpak info after the batch:\n%s", perm)
	}
	if h := termOf(t, f.p.PermissionIndex(), "share:network").Apps[plain]; h.Granted || h.Source != "user-app" {
		t.Errorf("index after: %+v", h)
	}
	if err := f.p.UndoBatch(); err != nil {
		t.Fatal(err)
	}
	if after := f.read(t, plainOver); after != before {
		t.Errorf("undo: %q, want %q", after, before)
	}
	if err := f.p.UndoBatch(); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("second undo: %v", err)
	}
}

func TestBatchAllowReset(t *testing.T) {
	f := newFixture(t)
	const sys = "system/org.example.Sys"
	b := Batch{Apps: []string{sys}, Changes: []BatchChange{
		{Term: "share:network", Op: "allow"},
		{Term: "session-bus=org.example.Bus", Op: "allow"},
		{Term: "filesystem:other=~/Games", Op: "allow"},
	}}
	if _, err := f.p.ApplyBatch(b); err != nil {
		t.Fatal(err)
	}
	perm := string(f.fp.ShowPermissions(t, true, "org.example.Sys"))
	for _, w := range []string{"network", "org.example.Bus=talk", "~/Games"} {
		if !strings.Contains(perm, w) {
			t.Errorf("allow: %q missing in\n%s", w, perm)
		}
	}
	b.Changes = []BatchChange{{Term: "share:network", Op: "reset"}, {Term: "session-bus=org.example.Bus", Op: "reset"},
		{Term: "filesystem:other=~/Games", Op: "reset"}}
	if _, err := f.p.ApplyBatch(b); err != nil {
		t.Fatal(err)
	}
	if f.exists(t, f.p.paths.UserAppOverridePath("org.example.Sys")) {
		t.Error("reset left an override behind")
	}
	if _, err := f.p.PreviewBatch(Batch{Apps: []string{sys}, Changes: []BatchChange{{Term: "nope", Op: "deny"}}}); err == nil {
		t.Error("unknown term accepted")
	}
}
