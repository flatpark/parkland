package diskuse

import (
	"context"
	"sync"
	"time"
)

// States of a measurement.
const (
	StateNone    = ""        // never asked for
	StateRunning = "running" // Size is the running total
	StateDone    = "done"
	StateError   = "error"
)

// Status is where a measurement is.
type Status struct {
	State string `json:"state,omitempty"`
	Result
	Error string `json:"error,omitempty"`
	// When is when it finished (the session cache's age).
	When time.Time `json:"when,omitzero"`
}

type job struct {
	status Status
	opts   Options
	cancel context.CancelFunc
	gen    int
}

// Runner measures in the background and keeps the results for the
// session: a path measured once is not measured again until Forget. At
// most Parallel measurements run at once; the others wait their turn.
type Runner struct {
	// Parallel is how many paths are measured at once (default 2).
	Parallel int

	mu   sync.Mutex
	jobs map[string]*job
	sem  chan struct{}
	gen  int
}

// NewRunner makes a runner.
func NewRunner() *Runner { return &Runner{jobs: map[string]*job{}} }

func (r *Runner) slots() chan struct{} {
	if r.sem == nil {
		n := r.Parallel
		if n <= 0 {
			n = 2
		}
		r.sem = make(chan struct{}, n)
	}
	return r.sem
}

// Start begins measuring path unless it is measured or being measured.
func (r *Runner) Start(path string, o Options) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.jobs[path]; ok && (j.status.State == StateRunning || j.status.State == StateDone) {
		return
	}
	r.gen++
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{status: Status{State: StateRunning}, opts: o, cancel: cancel, gen: r.gen}
	r.jobs[path] = j
	sem := r.slots()
	o.Progress = func(s Size) {
		r.mu.Lock()
		if r.jobs[path] == j {
			j.status.Size = s
		}
		r.mu.Unlock()
	}
	go func() {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}
		defer func() { <-sem }()
		measure := Measure
		if o.Via != nil {
			measure = o.Via
		}
		res, err := measure(ctx, path, o)
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.jobs[path] != j {
			return // forgotten meanwhile
		}
		j.status = Status{State: StateDone, Result: res, When: time.Now()}
		if err != nil {
			j.status = Status{State: StateError, Error: err.Error(), When: time.Now()}
		}
		cancel()
	}()
}

// Get is a path's status (State "" when never started).
func (r *Runner) Get(path string) Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.jobs[path]; ok {
		s := j.status
		if s.Children != nil {
			c := make(map[string]Size, len(s.Children))
			for k, v := range s.Children {
				c[k] = v
			}
			s.Children = c
		}
		return s
	}
	return Status{}
}

// Forget drops what is known of paths (cancelling running measurements),
// so the next Start measures again.
func (r *Runner) Forget(paths ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range paths {
		if j, ok := r.jobs[p]; ok {
			j.cancel()
			delete(r.jobs, p)
		}
	}
}

// Wait blocks until none of paths is running (or ctx ends).
func (r *Runner) Wait(ctx context.Context, paths ...string) error {
	for {
		running := false
		for _, p := range paths {
			if r.Get(p).State == StateRunning {
				running = true
				break
			}
		}
		if !running {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}
