//go:build unix

package cli

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"ya-music/ui"

	tea "charm.land/bubbletea/v2"
)

type signalTestModel struct {
	signal   syscall.Signal
	finished bool
}

func (m *signalTestModel) Init() tea.Cmd {
	return func() tea.Msg {
		if err := syscall.Kill(os.Getpid(), m.signal); err != nil {
			panic(err)
		}
		return nil
	}
}

func (m *signalTestModel) View() tea.View { return tea.View{} }

func (m *signalTestModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case ui.ShutdownRequestedMsg:
		// Keep the event loop running while the session drains.
		return m, tea.Tick(50*time.Millisecond, func(time.Time) tea.Msg { return ui.DownloadEndMsg{} })
	case ui.DownloadEndMsg:
		m.finished = true
		return m, tea.Quit
	}
	return m, nil
}

func TestTUISignalsWaitForCancellation(t *testing.T) {
	const helper = "GO_TEST_TUI_SIGNALS"
	if os.Getenv(helper) == "1" {
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
			model := &signalTestModel{signal: sig}
			if err := runTUIProgram(model, tea.WithInput(nil), tea.WithoutRenderer()); err != nil {
				t.Fatalf("%v: %v", sig, err)
			}
			if !model.finished {
				t.Fatalf("%v: exited before cancellation completed", sig)
			}
		}
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTUISignalsWaitForCancellation$")
	cmd.Env = append(os.Environ(), helper+"=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("signal subprocess: %v\n%s", err, output)
	}
}
