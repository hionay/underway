// Package run is the single place external commands (gh, git, rex, claude) are executed, so tests can swap in a fake.
package run

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Runner runs a command and returns its stdout.
type Runner interface {
	Output(ctx context.Context, name string, args ...string) ([]byte, error)
	// OutputIn is Output with the working directory set to dir.
	OutputIn(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

// leftover is how long a command's children may hold its output open once it is killed or done.
const leftover = time.Second

// Exec runs real processes.
type Exec struct{}

func (e Exec) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	return e.OutputIn(ctx, "", name, args...)
}

func (Exec) OutputIn(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	c.WaitDelay = leftover // without it a child that keeps stdout open outlasts ctx's timeout
	out, err := c.Output()
	if errors.Is(err, exec.ErrWaitDelay) { // the command itself exited with 0
		err = nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 { // "exit status 1" alone says nothing in the status bar
		err = fmt.Errorf("%s: %s", name, strings.TrimSpace(string(ee.Stderr)))
	}
	return out, err
}

// Fake records every call and answers with Fn.
type Fake struct {
	Fn    func(name string, args []string) ([]byte, error)
	mu    sync.Mutex
	calls []string
}

func (f *Fake) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f.OutputIn(ctx, "", name, args...)
}

// OutputIn records the call as "(dir) name args" when dir is set.
func (f *Fake) OutputIn(_ context.Context, dir, name string, args ...string) ([]byte, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	if dir != "" {
		line = "(" + dir + ") " + line
	}
	f.mu.Lock()
	f.calls = append(f.calls, line)
	f.mu.Unlock()
	return f.Fn(name, args)
}

// Calls returns the recorded argv lines, space-joined.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}
