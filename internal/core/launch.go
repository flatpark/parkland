package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/flatpark/parkland/internal/installs"
)

// Starting an app (the Run button by Restore defaults): the host's
// `flatpak run`, through flatpak-spawn --host in a sandbox, so it needs
// the management mode like uninstalling. The app keeps running after
// Parkland quits (its own session).

// Launcher starts argv and returns once it has run for a moment, with an
// error when it failed or exited non-zero at once (tests inject one).
type Launcher func(argv []string) error

// launchWait is how long a start is watched for an early failure.
const launchWait = 2 * time.Second

// ExecLauncher starts argv in its own session. Output is kept only up to
// a few KiB, for the error of an early exit.
func ExecLauncher(argv []string) error {
	cmd := exec.Command(argv[0], argv[1:]...)
	out := &capped{max: 8 << 10}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			msg := strings.TrimSpace(out.String())
			if msg == "" {
				msg = ee.Error()
			}
			return errors.New(msg)
		}
		return err
	case <-time.After(launchWait):
		return nil // still running; the goroutine reaps it
	}
}

// capped is a writer that keeps the first max bytes.
type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (c *capped) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(b[:min(len(b), room)])
	}
	return len(b), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// RunCommand is the host's command line that starts app a, as the About
// tab shows it.
func RunCommand(a *installs.App) []string {
	return []string{"flatpak", "run", InstallationFlag(a.Installation), "--branch=" + a.Branch, "--arch=" + a.Arch, a.ID}
}

// ErrSelfLaunch: Parkland does not start itself.
var ErrSelfLaunch = errors.New("Parkland is already running")

// Launch starts the app on the host.
func (p *Parkland) Launch(key string) error {
	a, err := p.find(key)
	if err != nil {
		return err
	}
	if a.ID == SelfID {
		return ErrSelfLaunch
	}
	if !p.Management().Active {
		return ErrNoManagement
	}
	launch := p.launch
	if launch == nil {
		launch = ExecLauncher
	}
	if err := launch(p.hostCommand(RunCommand(a)...)); err != nil {
		return fmt.Errorf("flatpak run %s: %w", a.ID, err)
	}
	return nil
}

// stopScript stops every running instance of app $1 on the host (flatpak
// kill: no chance to save) and waits up to 10 seconds until flatpak ps
// no longer lists it. An app that does not run is no error.
const stopScript = `running() { flatpak ps --columns=application | grep -qxF "$1"; }
running "$1" || exit 0
flatpak kill "$1" || exit
i=0
while running "$1"; do
  i=$((i+1)); [ "$i" -ge 50 ] && { echo "$1 is still running" >&2; exit 1; }
  sleep 0.2
done`

// RestartApp stops the app (all its instances) and starts it again, so
// it reads its overrides again. It forces the app closed: unsaved work is
// lost, which the window says before it calls this.
func (p *Parkland) RestartApp(key string) error {
	a, err := p.find(key)
	if err != nil {
		return err
	}
	if a.ID == SelfID {
		return ErrSelfLaunch
	}
	if !p.Management().Active {
		return ErrNoManagement
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if r := p.runHost(ctx, p.hostCommand("sh", "-c", stopScript, "sh", a.ID)); !r.OK {
		msg := strings.TrimSpace(r.Output)
		if msg == "" {
			msg = r.Error
		}
		return fmt.Errorf("flatpak kill %s: %s", a.ID, msg)
	}
	return p.Launch(key)
}
