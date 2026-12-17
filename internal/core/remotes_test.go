package core

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// hostRemotesOut is `flatpak remotes --user --show-disabled
// --columns=` remoteColumns as flatpak prints it to a pipe.
const hostRemotesOut = "flathub\tFlathub\thttps://dl.flathub.org/repo/\t-\t1\tuser\thttps://flathub.org/\tCentral repository of Flatpak applications\tCentral repository of Flatpak applications\n" +
	"flatpark\tFlatPark\thttps://dl.flatpark.org/\t-\t1\tuser\t-\tYet another Flatpak hub\t-\n" +
	"test\t-\tfile:///tmp/repo\t-\t1\tuser,disabled,no-gpg-verify\t-\t-\t-\n"

func TestParseRemotes(t *testing.T) {
	got := parseRemotes(hostRemotesOut + "\n")
	want := []RemoteRow{
		{Name: "flathub", Title: "Flathub", URL: "https://dl.flathub.org/repo/", Priority: "1", Homepage: "https://flathub.org/",
			Comment: "Central repository of Flatpak applications", Description: "Central repository of Flatpak applications"},
		{Name: "flatpark", Title: "FlatPark", URL: "https://dl.flatpark.org/", Priority: "1", Comment: "Yet another Flatpak hub"},
		{Name: "test", URL: "file:///tmp/repo", Priority: "1", Disabled: true, Options: []string{"no-gpg-verify"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestProtectedRemote(t *testing.T) {
	for _, c := range []struct {
		name, url string
		want      bool
	}{
		{"flathub", "https://dl.flathub.org/repo/", true},
		{"anything", "https://dl.flathub.org/repo", true},
		{"flathub", "https://flathub.org/repo/", true},
		{"flathub-beta", "https://dl.flathub.org/beta-repo/", false},
		{"flatpark", "https://dl.flatpark.org/", true},
		{"fp", "https://dl.flatpark.org", true},
		{"flatpark-pr12", "https://test.flatpark.org/pr12/", false},
		{"flathub", "https://example.org/repo/", false},
		{"flathub", "", true},
		{"flatpark", "", true},
		{"gnome-nightly", "", false},
	} {
		if got := protectedRemote(c.name, c.url); got != c.want {
			t.Errorf("%s %s: %v", c.name, c.url, got)
		}
	}
}

// remotesHost answers flatpak remotes with hostRemotesOut, everything
// else with success.
func remotesHost(argv []string) (string, int) {
	if len(argv) > 3 && argv[2] == "flatpak" && argv[3] == "remotes" {
		if argv[4] == "--user" {
			return hostRemotesOut, 0
		}
		return "", 0
	}
	return "", 0
}

func TestRemotes(t *testing.T) {
	p, f, ran := managed(t, infoWith, remotesHost)
	user := f.fp.UserDir
	r := p.Remotes(context.Background())
	if len(r.Unread) != 0 || len(r.Errors) != 0 {
		t.Fatalf("unread %v %v", r.Unread, r.Errors)
	}
	if (*ran)[0][3] != "remotes" || !strings.HasPrefix(strings.Join((*ran)[0], " "), "flatpak-spawn --host flatpak remotes --user --show-disabled") {
		t.Errorf("ran %v", *ran)
	}
	byName := map[string]RemoteRow{}
	for _, row := range r.Remotes {
		if row.InstallPath == user {
			byName[row.Name] = row
		}
	}
	if !byName["flathub"].Protected || !byName["flatpark"].Protected || byName["test"].Protected {
		t.Errorf("protected: %+v", byName)
	}
	// The fixture's apps come from the remote "test".
	if len(byName["test"].Apps) == 0 || len(byName["flathub"].Apps) != 0 || !byName["test"].Disabled {
		t.Errorf("test: %+v", byName["test"])
	}
	// FlatPark has no homepage of its own here: Parkland's.
	if byName["flatpark"].Homepage != "https://flatpark.org/" || byName["flathub"].Homepage != "https://flathub.org/" {
		t.Errorf("homepages: %q %q", byName["flatpark"].Homepage, byName["flathub"].Homepage)
	}
	// Every preset is offered (the page leaves out what an installation
	// has), Flathub and FlatPark first; Parkland's own installation first.
	if len(r.Presets) < 3 || r.Presets[0].Name != "flathub" || r.Presets[1].Name != "flatpark" || len(r.Installations) == 0 {
		t.Errorf("presets %v installations %v", r.Presets, r.Installations)
	}
	for _, pr := range r.Presets {
		if pr.Title == "" || pr.Repo == "" {
			t.Errorf("preset %+v", pr)
		}
	}
	if r.SelfInstall != user {
		t.Errorf("self install %q", r.SelfInstall)
	}

	// Without the mode, the installations' repo/config.
	off, offF, offRan := managed(t, infoWithout, remotesHost)
	user = offF.fp.UserDir
	r = off.Remotes(context.Background())
	if len(*offRan) != 0 {
		t.Errorf("ran %v", *offRan)
	}
	found := false
	for _, row := range r.Remotes {
		if row.Name == "test" && row.InstallPath == user {
			found = len(row.Apps) > 0 && row.URL != "" && contains(row.Options, "no-gpg-verify")
		}
	}
	if !found && flatpaktest.Available() {
		t.Errorf("repo/config: %+v %v", r.Remotes, r.Unread)
	}
}

func TestRemoteActions(t *testing.T) {
	ctx := context.Background()
	p, f, ran := managed(t, infoWith, remotesHost)
	user := f.fp.UserDir
	last := func() string { return strings.Join((*ran)[len(*ran)-1], " ") }

	// Flathub and FlatPark are neither deleted nor disabled; enabling is
	// fine.
	for _, name := range []string{"flathub", "flatpark"} {
		*ran = nil
		if _, err := p.DeleteRemote(ctx, user, name); !errors.Is(err, ErrProtectedRemote) {
			t.Errorf("delete %s: %v", name, err)
		}
		if _, err := p.SetRemoteEnabled(ctx, user, name, false); !errors.Is(err, ErrProtectedRemote) {
			t.Errorf("disable %s: %v", name, err)
		}
		for _, argv := range *ran {
			if argv[3] != "remotes" {
				t.Errorf("ran %v", argv)
			}
		}
	}
	if r, err := p.SetRemoteEnabled(ctx, user, "flathub", true); err != nil || !r.OK || last() != "flatpak-spawn --host flatpak remote-modify --user --enable flathub" {
		t.Errorf("enable: %v %v", err, last())
	}

	if r, err := p.DeleteRemote(ctx, user, "test"); err != nil || !r.OK || last() != "flatpak-spawn --host flatpak remote-delete --user --force test" {
		t.Errorf("delete: %v %v", err, last())
	}
	if _, err := p.SetRemoteEnabled(ctx, user, "test", false); err != nil || last() != "flatpak-spawn --host flatpak remote-modify --user --disable test" {
		t.Errorf("disable: %v %v", err, last())
	}
	if _, err := p.DeleteRemote(ctx, user, "nope"); !errors.Is(err, ErrNoRemote) {
		t.Errorf("missing: %v", err)
	}
	if _, err := p.DeleteRemote(ctx, "/nowhere", "test"); !errors.Is(err, ErrNotListed) {
		t.Errorf("installation: %v", err)
	}

	// Adding.
	add := RemoteAdd{Install: user, Name: "gnome-nightly", Title: "GNOME Nightly", Location: "https://nightly.gnome.org/gnome-nightly.flatpakrepo"}
	if r, err := p.AddRemote(ctx, add); err != nil || !r.OK ||
		last() != "flatpak-spawn --host flatpak remote-add --user --title=GNOME Nightly gnome-nightly https://nightly.gnome.org/gnome-nightly.flatpakrepo" {
		t.Errorf("add: %v %v", err, last())
	}
	*ran = nil
	for _, bad := range []RemoteAdd{
		{Install: user, Name: "flathub", Location: "https://dl.flathub.org/repo/flathub.flatpakrepo"},
		{Install: user, Name: "-x", Location: "https://example.org/x.flatpakrepo"},
		{Install: user, Name: "a/b", Location: "https://example.org/x.flatpakrepo"},
		{Install: user, Name: "ok", Location: "--from"},
		{Install: user, Name: "ok", Location: ""},
		{Install: user, Name: "ok", Title: "a\nb", Location: "https://example.org/x.flatpakrepo"},
	} {
		if _, err := p.AddRemote(ctx, bad); err == nil {
			t.Errorf("added %+v", bad)
		}
	}
	for _, argv := range *ran {
		if argv[3] != "remotes" {
			t.Errorf("ran %v", argv)
		}
	}

	// Without the mode nothing runs.
	off, offF, offRan := managed(t, infoWithout, remotesHost)
	add.Install = offF.fp.UserDir
	if _, err := off.DeleteRemote(ctx, add.Install, "test"); !errors.Is(err, ErrNoManagement) {
		t.Errorf("no mode: %v", err)
	}
	if _, err := off.AddRemote(ctx, add); !errors.Is(err, ErrNoManagement) || len(*offRan) != 0 {
		t.Errorf("no mode: %v %v", err, *offRan)
	}
}

func TestOriginRemotes(t *testing.T) {
	p, f, _ := managed(t, infoWithout, remotesHost)
	in, err := p.remoteInstallation(f.fp.UserDir)
	if err != nil {
		t.Fatal(err)
	}
	rows := originRemotes(in, p.apps, map[string]int{"flathub": 2})
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
		if !r.Partial {
			t.Errorf("not partial: %+v", r)
		}
		if r.Name == "flathub" && (r.URL != "https://dl.flathub.org/repo/" || !protectedRemote(r.Name, r.URL)) {
			t.Errorf("flathub: %+v", r)
		}
	}
	if !reflect.DeepEqual(names, []string{"flathub", "test"}) {
		t.Errorf("names %v", names)
	}
}
