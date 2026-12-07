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
	link     string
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

// newSettingFlagSet creates the command's flag set and registers the shared
// settings flags. setup, when not nil, registers command-specific flags
// before the shared ones.
func newSettingFlagSet(name string, stderr io.Writer, setup func(*flag.FlagSet)) (*flag.FlagSet, *config.Flags) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	if setup != nil {
		setup(flags)
	}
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
	flags, settingFlags := newSettingFlagSet("yamdl", stderr, nil)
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
	flags, settingFlags := newSettingFlagSet("yamdl download", stderr, func(flags *flag.FlagSet) {
		flags.StringVar(&options.token, "token", "", "Yandex Music authentication token (required)")
		flags.StringVar(&options.link, "link", "", "Yandex Music track, album, artist, playlist, or chart URL (required)")
		flags.Usage = func() {
			fmt.Fprintln(stderr, "Usage: yamdl download --token TOKEN --link URL [options]")
			flags.PrintDefaults()
		}
	})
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
	if strings.TrimSpace(options.link) == "" {
		fmt.Fprintln(stderr, "--link is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	settings, ok := resolveSettings(settingFlags, stderr)
	if !ok {
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	options.settings = settings
	options.token = strings.TrimSpace(options.token)
	options.link = strings.TrimSpace(options.link)
	return parseOutcome[downloadOptions]{options: options, proceed: true}
}

func parseConfigOptions(args []string, stderr io.Writer) parseOutcome[config.Settings] {
	flags, settingFlags := newSettingFlagSet("yamdl config", stderr, func(flags *flag.FlagSet) {
		flags.Usage = func() {
			fmt.Fprintln(stderr, "Usage: yamdl config [options]")
			fmt.Fprintln(stderr, "Prints the effective settings and where each value comes from.")
			flags.PrintDefaults()
		}
	})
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
