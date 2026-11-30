package cli

import (
	"fmt"
	"io"
	"text/tabwriter"
	"ya-music/internal/config"
)

// runConfig prints the effective settings and where each value comes from.
// It reads no token and does not contact Yandex Music.
func runConfig(args []string, stdout, stderr io.Writer) int {
	parsed := parseConfigOptions(args, stderr)
	if !parsed.proceed {
		return parsed.exitCode
	}
	writeSettings(stdout, parsed.options.settings)
	return 0
}

func writeSettings(w io.Writer, settings config.Settings) {
	if settings.ConfigFile == "" {
		fmt.Fprintf(w, "Config file: none (%s not found)\n\n", config.DefaultPath)
	} else {
		fmt.Fprintf(w, "Config file: %s (%s)\n\n", settings.ConfigFile, settings.ConfigFileSource)
	}
	table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, entry := range settings.Entries() {
		fmt.Fprintf(table, "%s\t%s\t%s\n", entry.Key, entry.Value, entry.Source)
	}
	_ = table.Flush()
}
