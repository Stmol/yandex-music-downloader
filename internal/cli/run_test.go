package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunDispatchesHelpToTheSelectedCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want []string
	}{
		{name: "tui", args: []string{"--help"}, want: []string{"Usage of yamdl:", "yamdl [options]", "TUI", "yamdl download", "yamdl config", "yamdl --version"}},
		{name: "download", args: []string{"download", "--help"}, want: []string{"Usage: yamdl download --token TOKEN (--link URL [--link URL ...] | --file PATH) [options]"}},
		{name: "config", args: []string{"config", "--help"}, want: []string{"Usage: yamdl config [options]"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := Run(tt.args, &stdout, &stderr); got != 0 {
				t.Fatalf("Run(%q) exit code = %d, want 0; stderr = %q", tt.args, got, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", stdout.String())
			}
			for _, want := range append(tt.want, "YAMDL_CONCURRENCY") {
				if !strings.Contains(stderr.String(), want) {
					t.Errorf("stderr = %q, want %q", stderr.String(), want)
				}
			}
		})
	}
}

func TestRunVersionWritesVersionToStdoutWithoutStartingTUI(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if got := Run([]string{"--version"}, &stdout, &stderr); got != 0 {
		t.Fatalf("Run(--version) exit code = %d, want 0; stderr = %q", got, stderr.String())
	}
	if got, want := stdout.String(), "dev\n"; got != want {
		t.Fatalf("stdout = %q, want %q", got, want)
	}
	if got := stderr.String(); got != "" {
		t.Fatalf("stderr = %q, want empty", got)
	}
}

func TestRunVersionRejectsExtraArguments(t *testing.T) {
	var stdout, stderr bytes.Buffer

	if got := Run([]string{"--version", "extra"}, &stdout, &stderr); got != 2 {
		t.Fatalf("Run(--version extra) exit code = %d, want 2", got)
	}
	if !strings.Contains(stderr.String(), "--version does not accept arguments") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestIsKnownProblematicTerm(t *testing.T) {
	tests := []struct {
		name string
		term string
		want bool
	}{
		{name: "xterm", term: "xterm", want: true},
		{name: "xterm 256 color", term: "xterm-256color", want: false},
		{name: "screen 256 color", term: "screen-256color", want: false},
		{name: "tmux 256 color", term: "tmux-256color", want: false},
		{name: "empty", term: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isKnownProblematicTerm(tt.term); got != tt.want {
				t.Fatalf("isKnownProblematicTerm(%q) = %v, want %v", tt.term, got, tt.want)
			}
		})
	}
}

func TestProblematicTermWarning(t *testing.T) {
	warning := problematicTermWarning("xterm")

	for _, want := range []string{
		"TERM=xterm",
		"Colors, selected row highlighting, and focus/navigation",
		"export TERM=xterm-256color",
	} {
		if !strings.Contains(warning, want) {
			t.Fatalf("warning does not contain %q:\n%s", want, warning)
		}
	}
}
