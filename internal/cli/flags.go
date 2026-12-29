package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"ya-music/internal/config"
)

type parseOutcome[T any] struct {
	options  T
	exitCode int
	proceed  bool
}

type downloadOptions struct {
	token    string
	links    []string
	settings config.Settings
}

// parseFlags parses args and reports the exit code when the command must stop.
func parseFlags(flags *flag.FlagSet, args []string) (int, bool) {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, false
		}
		return 2, false
	}
	return 0, true
}

func newSettingFlagSet(name string, stderr io.Writer) (*flag.FlagSet, *config.Flags) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	return flags, config.RegisterFlags(flags)
}

func resolveSettings(settingFlags *config.Flags, stderr io.Writer) (config.Settings, bool) {
	settings, err := config.Resolve(settingFlags, os.LookupEnv)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return config.Settings{}, false
	}
	return settings, true
}

func parseTUIOptions(args []string, stderr io.Writer) parseOutcome[config.Settings] {
	flags, settingFlags := newSettingFlagSet("yamdl", stderr)
	if code, ok := parseFlags(flags, args); !ok {
		return parseOutcome[config.Settings]{exitCode: code}
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "unexpected command; use 'yamdl download --help' for batch downloads")
		return parseOutcome[config.Settings]{exitCode: 2}
	}
	settings, ok := resolveSettings(settingFlags, stderr)
	if !ok {
		return parseOutcome[config.Settings]{exitCode: 2}
	}
	return parseOutcome[config.Settings]{options: settings, proceed: true}
}

func parseDownloadOptions(args []string, stderr io.Writer) parseOutcome[downloadOptions] {
	options := downloadOptions{}
	flags, settingFlags := newSettingFlagSet("yamdl download", stderr)
	flags.StringVar(&options.token, "token", "", "Yandex Music authentication token (required)")
	flags.Func("link", "Yandex Music track, album, artist, playlist, or chart URL (required, repeatable)", func(value string) error {
		options.links = append(options.links, strings.TrimSpace(value))
		return nil
	})
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: yamdl download --token TOKEN --link URL [--link URL ...] [options]")
		flags.PrintDefaults()
	}
	if code, ok := parseFlags(flags, args); !ok {
		return parseOutcome[downloadOptions]{exitCode: code}
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "download does not accept positional arguments")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if strings.TrimSpace(options.token) == "" {
		fmt.Fprintln(stderr, "--token is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if len(options.links) == 0 || (len(options.links) == 1 && options.links[0] == "") {
		fmt.Fprintln(stderr, "--link is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	for i, link := range options.links {
		if link == "" {
			fmt.Fprintf(stderr, "--link %d must not be empty\n", i+1)
			return parseOutcome[downloadOptions]{exitCode: 2}
		}
	}
	settings, ok := resolveSettings(settingFlags, stderr)
	if !ok {
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	options.settings = settings
	options.token = strings.TrimSpace(options.token)
	return parseOutcome[downloadOptions]{options: options, proceed: true}
}

func parseConfigOptions(args []string, stderr io.Writer) parseOutcome[config.Settings] {
	flags, settingFlags := newSettingFlagSet("yamdl config", stderr)
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: yamdl config [options]")
		fmt.Fprintln(stderr, "Prints the effective settings and where each value comes from.")
		flags.PrintDefaults()
	}
	if code, ok := parseFlags(flags, args); !ok {
		return parseOutcome[config.Settings]{exitCode: code}
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "config does not accept positional arguments")
		return parseOutcome[config.Settings]{exitCode: 2}
	}
	settings, ok := resolveSettings(settingFlags, stderr)
	if !ok {
		return parseOutcome[config.Settings]{exitCode: 2}
	}
	return parseOutcome[config.Settings]{options: settings, proceed: true}
}
