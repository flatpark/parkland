package installs

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/flatpark/parkland/internal/flatpaktest"
)

// pngIcon is a valid square PNG (build-export validates icons).
func pngIcon(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := range img.Pix {
		img.Pix[i] = 0xff
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// listLines formats apps the way `flatpak list --app --columns=…` prints
// them: one tab-separated line per app.
func listLines(apps []*App) []string {
	var out []string
	for _, a := range apps {
		out = append(out, strings.Join([]string{a.ID, a.Origin, a.Installation.Name(), a.Branch, a.Arch}, "\t"))
	}
	sort.Strings(out)
	return out
}

func flatpakListLines(out []byte) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	sort.Strings(lines)
	return lines
}

const listColumns = "--columns=application,origin,installation,branch,arch"

// Isolated installations built by the real flatpak (user, default system
// and an installations.d one) list the same apps as `flatpak list`.
func TestListMatchesFlatpakIsolated(t *testing.T) {
	env := flatpaktest.New(t)
	app := func(id, extra string) flatpaktest.App {
		return flatpaktest.App{ID: id, Metadata: "[Application]\nname=" + id + "\nruntime=org.example.Platform/x86_64/1\ncommand=app\n" + extra}
	}
	a := app("org.example.First", "\n[Extension org.flatpark.Spawn]\ndirectory=lib/spawn\n")
	a.Desktop = "[Desktop Entry]\nType=Application\nName=First App\nIcon=org.example.First\n"
	a.Icon = pngIcon(t, 64)
	env.Install(t, a, true)
	env.Install(t, app("org.example.Second", ""), false)
	b := app("org.example.First", "")
	b.Branch = "beta"
	env.Install(t, b, false)

	// An installations.d installation, filled by copying the user one.
	extra := filepath.Join(env.Root, "extra")
	if err := os.MkdirAll(filepath.Join(env.ConfigDir, "installations.d"), 0o755); err != nil {
		t.Fatal(err)
	}
	conf := "[Installation \"extra\"]\nPath=" + extra + "\nDisplayName=Extra\nPriority=5\n"
	if err := os.WriteFile(filepath.Join(env.ConfigDir, "installations.d", "extra.conf"), []byte(conf), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(extra, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{"repo", "app/org.example.Second"} {
		if out, err := exec.Command("cp", "-a", filepath.Join(env.UserDir, src), filepath.Join(extra, src)).CombinedOutput(); err != nil {
			t.Fatalf("cp: %v %s", err, out)
		}
	}

	want := flatpakListLines(env.MustRun(t, "list", "--app", listColumns))
	ourEnv := Env{Getenv: func(k string) string {
		for _, kv := range env.Environ() {
			if strings.HasPrefix(kv, k+"=") {
				return strings.TrimPrefix(kv, k+"=")
			}
		}
		return ""
	}, Home: env.Home}
	insts, problems := Discover(ourEnv)
	apps, p2 := ListAll(insts, Options{})
	for _, p := range append(problems, p2...) {
		t.Errorf("problem: %v", p)
	}
	got := listLines(apps)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("ours\n%s\nflatpak list\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(got) != 5 {
		t.Errorf("expected 5 deployed app branches, got %d", len(got))
	}
	for _, a := range apps {
		if a.ID == "org.example.First" && a.Branch == "stable" {
			if a.Name != "First App" || !strings.HasSuffix(a.Icon, "64x64/apps/org.example.First.png") || !a.HasExtension("org.flatpark.Spawn") {
				t.Errorf("First = %+v", a)
			}
			if len(a.Commit) != 64 {
				t.Errorf("commit = %q", a.Commit)
			}
		}
	}
	// current points at the most recently installed branch of First.
	cur, _ := os.Readlink(filepath.Join(env.UserDir, "app", "org.example.First", "current"))
	for _, a := range apps {
		if a.ID == "org.example.First" && a.Installation.IsUser() && a.Current != (cur == a.Arch+"/"+a.Branch) {
			t.Errorf("%s current = %v (link %s)", a.Ref(), a.Current, cur)
		}
	}
}

// Read-only comparison with this machine's real installations. Skipped
// with -short, FPM_SKIP_HOST=1, or when there is no flatpak.
func TestListMatchesFlatpakHost(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host test skipped")
	}
	flatpaktest.Skip(t)
	cmd := exec.Command(flatpaktest.Binary, "list", "--app", listColumns)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("flatpak list: %v %s", err, stderr.String())
	}
	want := flatpakListLines(out)
	insts, problems := Discover(HostEnv())
	apps, p2 := ListAll(insts, Options{})
	for _, p := range append(problems, p2...) {
		t.Logf("problem: %v", p)
	}
	got := listLines(apps)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("ours\n%s\nflatpak list\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	t.Logf("%d apps match `flatpak list --app %s`", len(got), listColumns)
}
