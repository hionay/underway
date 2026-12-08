// Package run is the single place external commands (gh, git, rex, claude) are executed, so tests can swap in a fake.
package run

import (
	"context"
	"os/exec"
	"strings"
	"sync"
)

// Runner runs a command and returns its stdout.
type Runner interface {
	Output(ctx context.Context, name string, args ...string) ([]byte, error)
}

// Exec runs real processes.
type Exec struct{}

func (Exec) Output(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output()
}

// Fake records every call and answers with Fn.
type Fake struct {
	Fn    func(name string, args []string) ([]byte, error)
	mu    sync.Mutex
	calls []string
}

func (f *Fake) Output(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, strings.Join(append([]string{name}, args...), " "))
	f.mu.Unlock()
	return f.Fn(name, args)
}

// Calls returns the recorded argv lines, space-joined.
func (f *Fake) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}
