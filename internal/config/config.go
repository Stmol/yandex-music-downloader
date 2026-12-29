// Package config resolves the settings shared by the TUI and `yamdl download`.
//
// Every setting can come from four sources, from lowest to highest
// precedence: the built-in default, the config file, an environment variable,
// and a command-line flag. Names are derived from the config key: `snake_case`
// in the file, `YAMDL_` plus upper case in the environment, `--kebab-case` on
// the command line.
package config

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"
	"ya-music/internal/batch"
	"ya-music/utils"
	"ya-music/ya"

	"go.yaml.in/yaml/v3"
)

const (
	// DefaultPath is the config file read from the working directory when no
	// path is given. It is optional: a missing file is not an error.
	DefaultPath = "./yamdl.yaml"
	// PathFlag and PathEnv select another config file. A missing file at an
	// explicit path is an error.
	PathFlag = "config"
	PathEnv  = "YAMDL_CONFIG"

	envPrefix = "YAMDL_"
)

// SourceKind is the kind of source a setting value came from.
type SourceKind int

const (
	SourceDefault SourceKind = iota
	SourceFile
	SourceEnv
	SourceFlag
)

// Source tells where a setting value came from. Name is the config file path,
// the environment variable or the flag, such as "--format".
type Source struct {
	Kind SourceKind
	Name string
}

func (s Source) String() string {
	switch s.Kind {
	case SourceFile:
		return "config " + s.Name
	case SourceEnv:
		return "env " + s.Name
	case SourceFlag:
		return "flag " + s.Name
	default:
		return "default"
	}
}

// Settings are the resolved settings.
type Settings struct {
	Format      ya.AudioFormat
	DownloadDir string
	Concurrency int
	// Timeout limits the download of one audio file, in seconds; 0 disables it.
	Timeout   int
	SkipCover bool
	// ProxyURL is the parsed proxy URL, nil without a proxy.
	ProxyURL *url.URL

	// ConfigFile is the config file that was read, empty when none was.
	ConfigFile       string
	ConfigFileSource Source

	sources map[string]Source
}

// Source reports where the value of the setting with the given config key came from.
func (s Settings) Source(key string) Source {
	if src, ok := s.sources[key]; ok {
		return src
	}
	return Source{Kind: SourceDefault}
}

// Label names a setting in messages by the place its value came from, such as
// "--output", "YAMDL_DOWNLOAD_DIR" or "download_dir in ./yamdl.yaml".
func (s Settings) Label(key string) string {
	src := s.Source(key)
	switch src.Kind {
	case SourceFlag, SourceEnv:
		return src.Name
	case SourceFile:
		return key + " in " + src.Name
	default:
		return key
	}
}

// Show returns the value of a setting as `yamdl config` prints it; the proxy
// password is masked.
func (s Settings) Show(key string) string {
	def, ok := definitionByKey(key)
	if !ok {
		return ""
	}
	return def.show(s)
}

// Entry is one row of the effective configuration.
type Entry struct {
	Key    string
	Value  string
	Source Source
}

// Entries lists every setting with its value and source, in a stable order.
// Credentials in the proxy URL are masked.
func (s Settings) Entries() []Entry {
	entries := make([]Entry, 0, len(definitions))
	for _, def := range definitions {
		entries = append(entries, Entry{Key: def.key, Value: s.Show(def.key), Source: s.Source(def.key)})
	}
	return entries
}

// Defaults returns the built-in settings used when no source sets a value.
func Defaults() Settings {
	return Settings{
		Format:      ya.AudioFormatMP3,
		DownloadDir: utils.DefaultOutputDir,
		Concurrency: batch.DefaultConcurrency,
	}
}

type definition struct {
	key string
	// aliases are extra flag names kept for compatibility.
	aliases []string
	usage   string
	// defaultText is the default shown in the flag help, empty to omit it.
	defaultText string
	boolean     bool
	// set parses and validates a text value. The returned error is the reason
	// only; the caller names the source.
	set  func(*Settings, string) error
	show func(Settings) string
}

func (d definition) env() string  { return envPrefix + strings.ToUpper(d.key) }
func (d definition) flag() string { return strings.ReplaceAll(d.key, "_", "-") }
func (d definition) flagNames() []string {
	return append([]string{d.flag()}, d.aliases...)
}

// flagUsage is the help text of the flag with the given name.
func (d definition) flagUsage(name string) string {
	if name != d.flag() {
		return "alias of --" + d.flag() + ": " + d.usage
	}
	details := "env " + d.env()
	if d.defaultText != "" {
		details = "default " + d.defaultText + "; " + details
	}
	return d.usage + " (" + details + ")"
}

var definitions = []definition{
	{
		key:         "format",
		usage:       "audio `format`: mp3 or flac",
		defaultText: "mp3",
		set: func(s *Settings, text string) error {
			format := ya.AudioFormat(strings.ToLower(strings.TrimSpace(text)))
			if format != ya.AudioFormatMP3 && format != ya.AudioFormatFLAC {
				return errors.New("must be mp3 or flac")
			}
			s.Format = format
			return nil
		},
		show: func(s Settings) string { return string(s.Format) },
	},
	{
		key:         "download_dir",
		aliases:     []string{"output"},
		usage:       "`directory` for downloaded tracks",
		defaultText: utils.DefaultOutputDir,
		set: func(s *Settings, text string) error {
			dir := strings.TrimSpace(text)
			if dir == "" {
				return errors.New("must not be empty")
			}
			s.DownloadDir = dir
			return nil
		},
		show: func(s Settings) string { return s.DownloadDir },
	},
	{
		key:         "concurrency",
		usage:       "maximum `number` of simultaneous track downloads (1 to 8)",
		defaultText: strconv.Itoa(batch.DefaultConcurrency),
		set: func(s *Settings, text string) error {
			limit, err := strconv.Atoi(strings.TrimSpace(text))
			if err != nil || limit < 1 || limit > 8 {
				return errors.New("must be an integer from 1 to 8")
			}
			s.Concurrency = limit
			return nil
		},
		show: func(s Settings) string { return strconv.Itoa(s.Concurrency) },
	},
	{
		key:         "timeout",
		usage:       "download timeout in `seconds` for each audio file; 0 disables it",
		defaultText: "0",
		set: func(s *Settings, text string) error {
			seconds, err := strconv.Atoi(strings.TrimSpace(text))
			if err != nil {
				return errors.New("must be a whole number of seconds")
			}
			if seconds < 0 {
				return errors.New("must be >= 0 seconds")
			}
			s.Timeout = seconds
			return nil
		},
		show: func(s Settings) string { return strconv.Itoa(s.Timeout) },
	},
	{
		key:     "skip_cover",
		boolean: true,
		usage:   "skip downloading and embedding track cover images",
		set: func(s *Settings, text string) error {
			skip, err := strconv.ParseBool(strings.TrimSpace(text))
			if err != nil {
				return errors.New("must be true or false")
			}
			s.SkipCover = skip
			return nil
		},
		show: func(s Settings) string { return strconv.FormatBool(s.SkipCover) },
	},
	{
		key:   "proxy",
		usage: "proxy `URL`: http, https or socks5, [user:password@]host[:port]",
		set: func(s *Settings, text string) error {
			raw := strings.TrimSpace(text)
			if raw == "" {
				// An empty flag turns off a proxy set in the config file or environment.
				s.ProxyURL = nil
				return nil
			}
			proxyURL, err := utils.ParseProxyURL(raw)
			if err != nil {
				return err
			}
			s.ProxyURL = proxyURL
			return nil
		},
		show: func(s Settings) string { return redactProxy(s.ProxyURL) },
	},
}

func definitionByKey(key string) (definition, bool) {
	for _, def := range definitions {
		if def.key == key {
			return def, true
		}
	}
	return definition{}, false
}

// redactProxy shows a proxy URL with its password masked.
func redactProxy(proxyURL *url.URL) string {
	if proxyURL == nil {
		return "none"
	}
	if proxyURL.User == nil {
		return proxyURL.String()
	}
	if _, ok := proxyURL.User.Password(); !ok {
		return proxyURL.String()
	}
	// url.URL would percent-encode the mask, so it goes in after the user name;
	// the user name is escaped, so the first "@" ends the user info.
	shown := *proxyURL
	shown.User = url.User(proxyURL.User.Username())
	return strings.Replace(shown.String(), "@", ":***@", 1)
}

// flagValue keeps the text of a flag so that Resolve can apply it with the
// same validation as the other sources.
type flagValue struct {
	text    string
	boolean bool
}

func (v *flagValue) String() string {
	if v == nil {
		return ""
	}
	return v.text
}

func (v *flagValue) Set(text string) error {
	v.text = text
	return nil
}

func (v *flagValue) IsBoolFlag() bool { return v.boolean }

// Flags are the setting flags registered on one command.
type Flags struct {
	set    *flag.FlagSet
	path   flagValue
	values map[string]*flagValue
}

// RegisterFlags adds --config and a flag for every setting to set.
func RegisterFlags(set *flag.FlagSet) *Flags {
	flags := &Flags{set: set, values: make(map[string]*flagValue)}
	set.Var(&flags.path, PathFlag, fmt.Sprintf("config `file` (default %s if present; env %s)", DefaultPath, PathEnv))
	for _, def := range definitions {
		for _, name := range def.flagNames() {
			value := &flagValue{boolean: def.boolean}
			flags.values[name] = value
			set.Var(value, name, def.flagUsage(name))
		}
	}
	return flags
}

func (f *Flags) isSet(name string) bool {
	set := false
	f.set.Visit(func(fl *flag.Flag) {
		if fl.Name == name {
			set = true
		}
	})
	return set
}

// Resolve combines the defaults, the config file, environment variables and
// the flags set on the command line. lookupEnv is os.LookupEnv outside tests.
// Error messages name the source of the invalid value.
func Resolve(flags *Flags, lookupEnv func(string) (string, bool)) (Settings, error) {
	settings := Defaults()
	settings.sources = make(map[string]Source)

	if err := loadFile(&settings, flags, lookupEnv); err != nil {
		return Settings{}, err
	}

	for _, def := range definitions {
		name := def.env()
		if text, ok := lookupEnv(name); ok && strings.TrimSpace(text) != "" {
			if err := apply(&settings, def, text, Source{Kind: SourceEnv, Name: name}); err != nil {
				return Settings{}, err
			}
		}
	}

	if flags == nil {
		return settings, nil
	}
	for _, def := range definitions {
		var setName string
		for _, name := range def.flagNames() {
			if !flags.isSet(name) {
				continue
			}
			if setName != "" && flags.values[setName].text != flags.values[name].text {
				return Settings{}, fmt.Errorf("--%s and --%s set different values; use one of them", setName, name)
			}
			setName = name
		}
		if setName == "" {
			continue
		}
		src := Source{Kind: SourceFlag, Name: "--" + setName}
		if err := apply(&settings, def, flags.values[setName].text, src); err != nil {
			return Settings{}, err
		}
	}
	return settings, nil
}

func apply(settings *Settings, def definition, text string, src Source) error {
	if err := def.set(settings, text); err != nil {
		switch src.Kind {
		case SourceFile:
			return fmt.Errorf("invalid %s value in %s: %w", def.key, src.Name, err)
		default:
			return fmt.Errorf("invalid %s value: %w", src.Name, err)
		}
	}
	settings.sources[def.key] = src
	return nil
}

// loadFile reads the config file chosen by --config, YAMDL_CONFIG or the
// default path, in that order, and applies its values.
func loadFile(settings *Settings, flags *Flags, lookupEnv func(string) (string, bool)) error {
	path, src := DefaultPath, Source{Kind: SourceDefault}
	if flags != nil && flags.isSet(PathFlag) {
		path, src = strings.TrimSpace(flags.path.text), Source{Kind: SourceFlag, Name: "--" + PathFlag}
	} else if text, ok := lookupEnv(PathEnv); ok && strings.TrimSpace(text) != "" {
		path, src = strings.TrimSpace(text), Source{Kind: SourceEnv, Name: PathEnv}
	}
	if path == "" {
		return fmt.Errorf("invalid %s value: must not be empty", src.Name)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && src.Kind == SourceDefault {
			return nil
		}
		return fmt.Errorf("failed to read config file %s: %w", path, err)
	}
	settings.ConfigFile, settings.ConfigFileSource = path, src

	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("failed to parse config file %s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return fmt.Errorf("failed to parse config file %s: want key: value pairs at the top level", path)
	}

	seen := make(map[string]bool)
	fileSource := Source{Kind: SourceFile, Name: path}
	for i := 0; i+1 < len(root.Content); i += 2 {
		keyNode, valueNode := root.Content[i], root.Content[i+1]
		key := keyNode.Value
		def, ok := definitionByKey(key)
		if !ok {
			return fmt.Errorf("unknown setting %q in %s (line %d)", key, path, keyNode.Line)
		}
		if seen[key] {
			return fmt.Errorf("setting %q is repeated in %s (line %d)", key, path, keyNode.Line)
		}
		seen[key] = true
		if valueNode.Kind != yaml.ScalarNode {
			return fmt.Errorf("invalid %s value in %s: must be a single value", key, path)
		}
		if valueNode.Tag == "!!null" || strings.TrimSpace(valueNode.Value) == "" {
			continue
		}
		if err := apply(settings, def, valueNode.Value, fileSource); err != nil {
			return err
		}
	}
	return nil
}
