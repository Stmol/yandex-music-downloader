package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"ya-music/ui"
	"ya-music/utils"
	"ya-music/ya"

	tea "charm.land/bubbletea/v2"
)

func runTUI(args []string, stderr io.Writer) int {
	parsed := parseTUIOptions(args, stderr)
	if !parsed.proceed {
		return parsed.exitCode
	}

	if isKnownProblematicTerm(os.Getenv("TERM")) {
		fmt.Fprintln(stderr, problematicTermWarning(os.Getenv("TERM")))
		return 2
	}

	settings := parsed.options
	downloadLogger, client, err := newLoggedClient(settings.Timeout, settings.ProxyURL, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	defer downloadLogger.Close()

	downloadOptions := ya.DownloadOptions{SkipCover: settings.SkipCover, AudioFormat: settings.Format}
	model := ui.StartUiWithDownloadDir(client, downloadOptions, settings.DownloadDir)
	model.SetConcurrency(settings.Concurrency)

	downloadLogger.Info("application started",
		"log_path", downloadLogger.Path(),
		"download_timeout_seconds", settings.Timeout,
		"skip_cover", settings.SkipCover,
		"format", settings.Format,
		"config_file", settings.ConfigFile,
	)

	if os.Getenv("DEBUG") != "" {
		utils.CleanDebugLog()
	}

	if err := runTUIProgram(model); err != nil {
		downloadLogger.Error("application terminated with error", "error", err)
		return 1
	}

	downloadLogger.Info("application stopped")
	return 0
}

func runTUIProgram(model tea.Model, opts ...tea.ProgramOption) error {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer func() {
		signal.Stop(sigCh)
		close(sigCh)
	}()

	// Bubble Tea's default signal handler would quit before downloads drain.
	prog := tea.NewProgram(model, append(opts, tea.WithoutSignalHandler())...)

	go func() {
		if sig, ok := <-sigCh; ok {
			prog.Send(ui.ShutdownRequestedMsg{Reason: "signal_" + strings.ToLower(sig.String())})
		}
	}()

	_, err := prog.Run()
	return err
}

func isKnownProblematicTerm(term string) bool {
	return term == "xterm"
}

func problematicTermWarning(term string) string {
	return fmt.Sprintf(`Warning: TERM=%s is known to break this terminal UI.

Colors, selected row highlighting, and focus/navigation may not render correctly.
Run this before starting yamdl again:

  export TERM=xterm-256color
`, term)
}
