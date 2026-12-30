package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"ya-music/internal/config"
	"ya-music/source"
)

type parseOutcome[T any] struct {
	options  T
	exitCode int
	proceed  bool
}

type downloadOptions struct {
	json     bool
	token    string
	links    []downloadLink
	settings config.Settings
}

type downloadLink struct {
	url  string
	line int // Physical line in --file, or zero for --link.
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
	flags.Usage = func() {
		fmt.Fprintln(stderr, `Usage of yamdl:
  yamdl [options]           Start the interactive terminal UI (TUI)
  yamdl download [options]  Download tracks non-interactively
  yamdl config [options]    Print effective settings and their sources
  yamdl --version           Print the build version

Run 'yamdl download --help' or 'yamdl config --help' for command options.

TUI options:`)
		flags.PrintDefaults()
	}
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
	var invalidJSON bool
	flags.BoolFunc("json", "Stream JSON Lines to stdout for all input sources", func(value string) error {
		enabled, err := strconv.ParseBool(value)
		if err != nil {
			// Returning an error makes flag print the raw argument.
			invalidJSON = true
		}
		options.json = enabled
		return nil
	})
	flags.StringVar(&options.token, "token", "", "Yandex Music authentication token (required)")
	flags.Func("link", "Yandex Music track, album, artist, playlist, or chart URL (repeatable)", func(value string) error {
		options.links = append(options.links, downloadLink{url: strings.TrimSpace(value)})
		return nil
	})
	var files []string
	flags.Func("file", "Local UTF-8 file with one URL per line instead of --link (blank lines ignored)", func(value string) error {
		files = append(files, value)
		return nil
	})
	flags.Usage = func() {
		fmt.Fprintln(stderr, "Usage: yamdl download --token TOKEN (--link URL [--link URL ...] | --file PATH) [options]")
		flags.PrintDefaults()
		fmt.Fprintln(stderr, jsonDownloadHelp)
	}
	if code, ok := parseFlags(flags, args); !ok {
		return parseOutcome[downloadOptions]{exitCode: code}
	}
	if invalidJSON {
		fmt.Fprintln(stderr, "--json requires a boolean value")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "download does not accept positional arguments")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if strings.TrimSpace(options.token) == "" {
		fmt.Fprintln(stderr, "--token is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if len(files) > 0 && len(options.links) > 0 {
		fmt.Fprintln(stderr, "--link and --file cannot be used together")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if len(files) > 1 {
		fmt.Fprintln(stderr, "--file can only be specified once")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if len(files) == 1 {
		links, err := readLinksFile(files[0])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return parseOutcome[downloadOptions]{exitCode: 2}
		}
		options.links = links
	}
	if len(options.links) == 0 {
		fmt.Fprintln(stderr, "--link or --file is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	if len(options.links) == 1 && options.links[0].url == "" {
		fmt.Fprintln(stderr, "--link is required")
		return parseOutcome[downloadOptions]{exitCode: 2}
	}
	for i, link := range options.links {
		if link.url == "" {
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

func readLinksFile(path string) ([]downloadLink, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("--file requires a path")
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("--file does not exist")
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("--file must be a readable regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open --file for reading")
	}
	defer file.Close()

	var links []downloadLink
	invalidURLChar := func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }
	scanner := bufio.NewScanner(file)
	line := 0
	for scanner.Scan() {
		line++
		text := scanner.Text()
		if line == 1 {
			text = strings.TrimPrefix(text, "\uFEFF")
		}
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if !utf8.ValidString(text) {
			return nil, fmt.Errorf("--file line %d: invalid UTF-8", line)
		}
		if _, err := source.Parse(text); err != nil || strings.IndexFunc(text, invalidURLChar) >= 0 {
			return nil, fmt.Errorf("--file line %d: invalid Yandex Music URL", line)
		}
		links = append(links, downloadLink{url: text, line: line})
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, fmt.Errorf("--file line %d: line too long", line+1)
		}
		return nil, fmt.Errorf("cannot read --file at line %d", line+1)
	}
	if len(links) == 0 {
		return nil, errors.New("--file contains no links")
	}
	return links, nil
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
