package installs

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

// TestHelperLockProcess is not a test: run as a child process it takes a
// read lock on a file the way a running flatpak sandbox holds its .ref
// file, prints "locked" and waits for stdin to close.
func TestHelperLockProcess(t *testing.T) {
	path := os.Getenv("FPM_LOCK_FILE")
	if path == "" {
		t.Skip("helper process")
	}
	f, err := os.Open(path)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	lk := syscall.Flock_t{Type: syscall.F_RDLCK}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_SETLK, &lk); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	fmt.Println("locked")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	os.Exit(0)
}

func TestRunningInstances(t *testing.T) {
	run := t.TempDir()
	tr := tree{t, filepath.Join(run, ".flatpak")}
	old := time.Now().Add(-time.Minute)
	instance := func(id, info string, refAge time.Time) {
		tr.write(filepath.Join(id, "info"), info)
		tr.write(filepath.Join(id, ".ref"), "")
		if err := os.Chtimes(filepath.Join(tr.root, id, ".ref"), refAge, refAge); err != nil {
			t.Fatal(err)
		}
	}
	appInfo := func(id string) string {
		return "[Application]\nname=" + id + "\nruntime=runtime/org.example.Platform/x86_64/1\n\n[Instance]\ninstance-id=1\n"
	}
	instance("100", appInfo("org.example.Fresh"), time.Now()) // just started: never stale
	instance("200", appInfo("org.example.Stale"), old)        // old and unlocked: gone
	instance("300", appInfo("org.example.Locked"), old)       // old but locked: running
	instance("400", "not a key file\n", time.Now())           // broken info: reported
	tr.write("500/info", appInfo("org.example.NoRef"))        // no .ref: kept, like flatpak
	instance("600-private", appInfo("org.example.Private"), time.Now())
	instance("abc", appInfo("org.example.NotNumeric"), time.Now())
	tr.write("700", "a file, not a directory")

	// Hold the .ref lock of 300 from another process.
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperLockProcess$")
	cmd.Env = append(os.Environ(), "FPM_LOCK_FILE="+filepath.Join(tr.root, "300", ".ref"))
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stdin.Close(); _ = cmd.Wait() }()
	if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "locked\n" {
		t.Fatalf("helper: %q", line)
	}

	e := Env{Getenv: func(k string) string { return map[string]string{"XDG_RUNTIME_DIR": run}[k] }}
	insts, problems := RunningInstances(e)
	var ids []string
	for _, i := range insts {
		ids = append(ids, i.ID+"="+i.AppID)
	}
	want := []string{"100=org.example.Fresh", "300=org.example.Locked", "500=org.example.NoRef"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("instances = %v, want %v", ids, want)
	}
	if len(problems) != 1 {
		t.Errorf("problems = %v", problems)
	}
	if insts[0].Runtime != "runtime/org.example.Platform/x86_64/1" {
		t.Errorf("runtime = %q", insts[0].Runtime)
	}
	apps, _ := RunningApps(e)
	if !apps["org.example.Locked"] || apps["org.example.Stale"] {
		t.Errorf("RunningApps = %v", apps)
	}
	// Nothing was removed (flatpak would garbage-collect 200).
	if _, err := os.Stat(filepath.Join(tr.root, "200")); err != nil {
		t.Errorf("stale instance dir touched: %v", err)
	}

	// No runtime directory at all.
	e2 := Env{Getenv: func(k string) string { return map[string]string{"XDG_RUNTIME_DIR": t.TempDir()}[k] }}
	if insts, problems := RunningInstances(e2); insts != nil || problems != nil {
		t.Errorf("empty: %v %v", insts, problems)
	}
}

// Read-only look at this session's instances: must not fail.
func TestHostRunningInstances(t *testing.T) {
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		t.Skip("host test skipped")
	}
	insts, problems := RunningInstances(HostEnv())
	for _, p := range problems {
		t.Errorf("problem: %v", p)
	}
	t.Logf("%d running instances", len(insts))
}

func TestFlatpakVersion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "info")
	if err := os.WriteFile(p, []byte("[Application]\nname=org.a.B\n\n[Instance]\ninstance-id=1\nflatpak-version=1.18.6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := FlatpakVersion(p); err != nil || v != "1.18.6" {
		t.Errorf("FlatpakVersion = %q, %v", v, err)
	}
	if _, err := FlatpakVersion(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing file")
	}
	// The instance info files of this session carry the same key.
	if testing.Short() || os.Getenv("FPM_SKIP_HOST") != "" {
		return
	}
	infos, _ := filepath.Glob(filepath.Join(HostEnv().InstancesDir(), "*", "info"))
	for _, info := range infos {
		if v, err := FlatpakVersion(info); err == nil && v != "" {
			t.Logf("%s: flatpak %s", info, v)
			break
		}
	}
}
