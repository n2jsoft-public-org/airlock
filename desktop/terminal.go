package main

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// terminal runs the commands the TUI hands its terminal to (airlock sso-login), one at a time, and
// shows them in the window: their output streams in, and a line typed there (an MFA code) reaches
// their standard input.
type terminal struct {
	// emit tells the window about a run: its start, a chunk of output, its end.
	emit func(termEvent)
	in   io.WriteCloser
	// stop kills the running command; nil when none runs.
	stop func()
	// run serializes the commands, as the TUI's TerminalHandoff does.
	run sync.Mutex
	mu  sync.Mutex
	id  int
}

// termEvent is one change of the terminal the window shows.
type termEvent struct {
	Purpose string `json:"purpose,omitempty"`
	Command string `json:"command,omitempty"`
	Output  string `json:"output,omitempty"`
	Err     string `json:"err,omitempty"`
	ID      int    `json:"id"`
	Done    bool   `json:"done,omitempty"`
}

var errNoCommand = errors.New("no command is waiting for input")

// Run runs name with args, purpose saying why; it implements jumphost.InteractiveFunc.
func (t *terminal) Run(ctx context.Context, purpose, name string, args ...string) error {
	t.run.Lock()
	defer t.run.Unlock()

	// The daemon names the command (airlock sso-login), as it does to the TUI's terminal handoff.
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // the command comes from the user's own daemon.
	cmd.SysProcAttr = noConsole()
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	t.mu.Lock()
	t.id++
	id := t.id
	t.in = in
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.in, t.stop = nil, nil
		t.mu.Unlock()
	}()

	t.emit(termEvent{ID: id, Purpose: purpose, Command: strings.Join(append([]string{name}, args...), " ")})
	if err = cmd.Start(); err != nil {
		t.emit(termEvent{ID: id, Done: true, Err: err.Error()})
		return err
	}
	t.mu.Lock()
	t.stop = func() { logErr("stop the sign-in command", cmd.Process.Kill()) }
	t.mu.Unlock()
	// Prompts end without a newline ("MFA code for …: "): stream what comes, as it comes.
	buf := make([]byte, 4096)
	for {
		n, readErr := out.Read(buf)
		if n > 0 {
			t.emit(termEvent{ID: id, Output: string(buf[:n])})
		}
		if readErr != nil {
			break
		}
	}
	err = cmd.Wait()
	done := termEvent{ID: id, Done: true}
	if err != nil {
		done.Err = err.Error()
	}
	t.emit(done)
	return err
}

// Input sends line to the running command, as if typed in its terminal.
func (t *terminal) Input(line string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.in == nil {
		return errNoCommand
	}
	_, err := io.WriteString(t.in, line+"\n")
	return err
}

// Cancel stops the running command, as ctrl+c would in its terminal.
func (t *terminal) Cancel() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.stop != nil {
		t.stop()
	}
}
