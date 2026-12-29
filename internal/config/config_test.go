package config

import (
	"flag"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ya-music/ya"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := vars[name]
		return value, ok
	}
}

func parseFlags(t *testing.T, args ...string) *Flags {
	t.Helper()
	set := flag.NewFlagSet("test", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	flags := RegisterFlags(set)
	require.NoError(t, set.Parse(args))
	return flags
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "yamdl.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestResolveUsesDefaultsWithoutSources(t *testing.T) {
	t.Chdir(t.TempDir())
	settings, err := Resolve(parseFlags(t), env(nil))
	require.NoError(t, err)

	assert.Equal(t, ya.AudioFormatMP3, settings.Format)
	assert.Equal(t, "./downloads", settings.DownloadDir)
	assert.Equal(t, 3, settings.Concurrency)
	assert.Equal(t, 0, settings.Timeout)
	assert.False(t, settings.SkipCover)
	assert.Nil(t, settings.ProxyURL)
	assert.Empty(t, settings.ConfigFile)
	for _, entry := range settings.Entries() {
		assert.Equal(t, Source{Kind: SourceDefault}, entry.Source, entry.Key)
	}
}

func TestResolvePrecedenceForEverySetting(t *testing.T) {
	tests := []struct {
		key                  string
		file, envValue, flag string
		got                  func(Settings) string
	}{
		{key: "format", file: "flac", envValue: "mp3", flag: "flac", got: func(s Settings) string { return string(s.Format) }},
		{key: "download_dir", file: "./file", envValue: "./env", flag: "./flag", got: func(s Settings) string { return s.DownloadDir }},
		{key: "concurrency", file: "1", envValue: "2", flag: "8", got: func(s Settings) string { return s.Show("concurrency") }},
		{key: "timeout", file: "10", envValue: "20", flag: "30", got: func(s Settings) string { return s.Show("timeout") }},
		{key: "skip_cover", file: "true", envValue: "false", flag: "true", got: func(s Settings) string { return s.Show("skip_cover") }},
		{key: "proxy", file: "http://file.local:1", envValue: "http://env.local:2", flag: "http://flag.local:3", got: func(s Settings) string { return s.ProxyURL.String() }},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			def, ok := definitionByKey(tt.key)
			require.True(t, ok)
			path := writeFile(t, tt.key+": "+tt.file+"\n")
			fileOnly := env(map[string]string{PathEnv: path})
			withEnv := env(map[string]string{PathEnv: path, def.env(): tt.envValue})

			settings, err := Resolve(parseFlags(t), fileOnly)
			require.NoError(t, err)
			assert.Equal(t, tt.file, tt.got(settings), "config file over default")
			assert.Equal(t, Source{Kind: SourceFile, Name: path}, settings.Source(tt.key))

			settings, err = Resolve(parseFlags(t), withEnv)
			require.NoError(t, err)
			assert.Equal(t, tt.envValue, tt.got(settings), "environment over config file")
			assert.Equal(t, Source{Kind: SourceEnv, Name: def.env()}, settings.Source(tt.key))

			settings, err = Resolve(parseFlags(t, "--"+def.flag()+"="+tt.flag), withEnv)
			require.NoError(t, err)
			assert.Equal(t, tt.flag, tt.got(settings), "flag over environment")
			assert.Equal(t, Source{Kind: SourceFlag, Name: "--" + def.flag()}, settings.Source(tt.key))
		})
	}
}

func TestResolveBooleansCanBeTurnedOffByHigherSources(t *testing.T) {
	path := writeFile(t, "skip_cover: true\n")

	settings, err := Resolve(parseFlags(t), env(map[string]string{PathEnv: path, "YAMDL_SKIP_COVER": "false"}))
	require.NoError(t, err)
	assert.False(t, settings.SkipCover)

	settings, err = Resolve(parseFlags(t, "--skip-cover=false"), env(map[string]string{"YAMDL_SKIP_COVER": "1"}))
	require.NoError(t, err)
	assert.False(t, settings.SkipCover)

	settings, err = Resolve(parseFlags(t, "--skip-cover"), env(nil))
	require.NoError(t, err)
	assert.True(t, settings.SkipCover)
}

func TestResolveIgnoresEmptyFileAndEnvironmentValues(t *testing.T) {
	path := writeFile(t, "format: \"\"\ndownload_dir:\nproxy: \"  \"\n")
	settings, err := Resolve(parseFlags(t), env(map[string]string{PathEnv: path, "YAMDL_DOWNLOAD_DIR": "   "}))
	require.NoError(t, err)

	assert.Equal(t, ya.AudioFormatMP3, settings.Format)
	assert.Equal(t, "./downloads", settings.DownloadDir)
	assert.Nil(t, settings.ProxyURL)
	assert.Equal(t, Source{Kind: SourceDefault}, settings.Source("download_dir"))
}

func TestResolveEmptyProxyFlagTurnsOffProxyFromOtherSources(t *testing.T) {
	path := writeFile(t, "proxy: socks5://127.0.0.1:1080\n")
	settings, err := Resolve(parseFlags(t, "--proxy="), env(map[string]string{PathEnv: path}))
	require.NoError(t, err)

	assert.Nil(t, settings.ProxyURL)
	assert.Equal(t, Source{Kind: SourceFlag, Name: "--proxy"}, settings.Source("proxy"))
}

func TestResolveNormalisesValues(t *testing.T) {
	settings, err := Resolve(parseFlags(t,
		"--format", " FLAC ", "--download-dir", " ./music ", "--timeout", " 15 ", "--proxy", " http://127.0.0.1 ",
	), env(nil))
	require.NoError(t, err)

	assert.Equal(t, ya.AudioFormatFLAC, settings.Format)
	assert.Equal(t, "./music", settings.DownloadDir)
	assert.Equal(t, 15, settings.Timeout)
	require.NotNil(t, settings.ProxyURL)
	assert.Equal(t, "127.0.0.1:80", settings.ProxyURL.Host)
}

func TestResolveErrorsNameTheSource(t *testing.T) {
	path := writeFile(t, "timeout: soon\n")
	tests := []struct {
		name  string
		flags []string
		env   map[string]string
		want  string
	}{
		{name: "flag", flags: []string{"--format", "aac"}, want: "invalid --format value: must be mp3 or flac"},
		{name: "alias flag", flags: []string{"--output", " "}, want: "invalid --output value: must not be empty"},
		{name: "environment", env: map[string]string{"YAMDL_TIMEOUT": "-5"}, want: "invalid YAMDL_TIMEOUT value: must be >= 0 seconds"},
		{name: "config file", env: map[string]string{PathEnv: path}, want: "invalid timeout value in " + path + ": must be a whole number of seconds"},
		{name: "boolean", env: map[string]string{"YAMDL_SKIP_COVER": "maybe"}, want: "invalid YAMDL_SKIP_COVER value: must be true or false"},
		{name: "proxy", flags: []string{"--proxy", "ftp://127.0.0.1"}, want: `invalid --proxy value: unsupported proxy scheme "ftp": want http, https, or socks5`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Resolve(parseFlags(t, tt.flags...), env(tt.env))
			require.Error(t, err)
			assert.EqualError(t, err, tt.want)
		})
	}
}

func TestResolveChoosesTheConfigFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	require.NoError(t, os.WriteFile("yamdl.yaml", []byte("format: flac\n"), 0o600))
	other := writeFile(t, "timeout: 7\n")
	third := writeFile(t, "timeout: 9\n")

	settings, err := Resolve(parseFlags(t), env(nil))
	require.NoError(t, err)
	assert.Equal(t, DefaultPath, settings.ConfigFile)
	assert.Equal(t, ya.AudioFormatFLAC, settings.Format)

	settings, err = Resolve(parseFlags(t), env(map[string]string{PathEnv: other}))
	require.NoError(t, err)
	assert.Equal(t, other, settings.ConfigFile)
	assert.Equal(t, Source{Kind: SourceEnv, Name: PathEnv}, settings.ConfigFileSource)
	assert.Equal(t, ya.AudioFormatMP3, settings.Format, "only one config file is read")
	assert.Equal(t, 7, settings.Timeout)

	settings, err = Resolve(parseFlags(t, "--config", third), env(map[string]string{PathEnv: other}))
	require.NoError(t, err)
	assert.Equal(t, third, settings.ConfigFile)
	assert.Equal(t, Source{Kind: SourceFlag, Name: "--config"}, settings.ConfigFileSource)
	assert.Equal(t, 9, settings.Timeout)
}

func TestResolveConfigFileErrors(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	tests := []struct {
		name    string
		content string
		flags   []string
		env     map[string]string
		want    string
	}{
		{name: "missing explicit file", flags: []string{"--config", missing}, want: "failed to read config file " + missing},
		{name: "empty --config", flags: []string{"--config", " "}, want: "invalid --config value: must not be empty"},
		{name: "unknown setting", content: "format: flac\ntoken: secret\n", want: `unknown setting "token" in %s (line 2)`},
		{name: "repeated setting", content: "format: flac\nformat: mp3\n", want: `setting "format" is repeated in %s (line 2)`},
		{name: "nested value", content: "download_dir:\n  path: ./music\n", want: "invalid download_dir value in %s: must be a single value"},
		{name: "not a mapping", content: "- format\n", want: "failed to parse config file %s: want key: value pairs at the top level"},
		{name: "invalid YAML", content: "format: [flac\n", want: "failed to parse config file %s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookup := tt.env
			want := tt.want
			if tt.content != "" {
				path := writeFile(t, tt.content)
				lookup = map[string]string{PathEnv: path}
				want = strings.ReplaceAll(want, "%s", path)
			}
			_, err := Resolve(parseFlags(t, tt.flags...), env(lookup))
			require.Error(t, err)
			assert.Contains(t, err.Error(), want)
		})
	}
}

func TestResolveAcceptsEmptyConfigFile(t *testing.T) {
	for _, content := range []string{"", "# only a comment\n"} {
		path := writeFile(t, content)
		settings, err := Resolve(parseFlags(t), env(map[string]string{PathEnv: path}))
		require.NoError(t, err)
		assert.Equal(t, path, settings.ConfigFile)
		assert.Equal(t, ya.AudioFormatMP3, settings.Format)
	}
}

func TestResolveDownloadDirAliasFlags(t *testing.T) {
	settings, err := Resolve(parseFlags(t, "--output", "./music"), env(nil))
	require.NoError(t, err)
	assert.Equal(t, "./music", settings.DownloadDir)
	assert.Equal(t, Source{Kind: SourceFlag, Name: "--output"}, settings.Source("download_dir"))

	settings, err = Resolve(parseFlags(t, "--output", "./music", "--download-dir", "./music"), env(nil))
	require.NoError(t, err)
	assert.Equal(t, "./music", settings.DownloadDir)

	_, err = Resolve(parseFlags(t, "--output", "./a", "--download-dir", "./b"), env(nil))
	assert.EqualError(t, err, "--download-dir and --output set different values; use one of them")
}

func TestEntriesMaskTheProxyPassword(t *testing.T) {
	settings, err := Resolve(parseFlags(t, "--proxy", "socks5://user:secret@127.0.0.1:1080"), env(nil))
	require.NoError(t, err)

	var proxy Entry
	for _, entry := range settings.Entries() {
		if entry.Key == "proxy" {
			proxy = entry
		}
	}
	assert.Equal(t, "socks5://user:***@127.0.0.1:1080", proxy.Value)
	assert.Equal(t, Source{Kind: SourceFlag, Name: "--proxy"}, proxy.Source)
	assert.Equal(t, "socks5://user:secret@127.0.0.1:1080", settings.ProxyURL.String(), "the real URL is kept for the client")
}

func TestRedactProxy(t *testing.T) {
	for raw, want := range map[string]string{
		"":                                 "none",
		"http://127.0.0.1:8080":            "http://127.0.0.1:8080",
		"http://user@127.0.0.1:8080":       "http://user@127.0.0.1:8080",
		"http://us%40er:p%40ss@proxy:3128": "http://us%40er:***@proxy:3128",
	} {
		var proxyURL *url.URL
		if raw != "" {
			var err error
			proxyURL, err = url.Parse(raw)
			require.NoError(t, err)
		}
		assert.Equal(t, want, redactProxy(proxyURL), raw)
	}
}

func TestEntriesListEverySettingInOrder(t *testing.T) {
	settings := Defaults()
	var keys []string
	for _, entry := range settings.Entries() {
		keys = append(keys, entry.Key)
	}
	assert.Equal(t, []string{"format", "download_dir", "concurrency", "timeout", "skip_cover", "proxy"}, keys)
}

func TestNamesAreDerivedFromTheConfigKey(t *testing.T) {
	for _, def := range definitions {
		assert.Equal(t, "YAMDL_"+strings.ToUpper(def.key), def.env())
		assert.Equal(t, strings.ReplaceAll(def.key, "_", "-"), def.flag())
	}
	def, _ := definitionByKey("download_dir")
	assert.Equal(t, "YAMDL_DOWNLOAD_DIR", def.env(), "the released variable keeps its name")
	assert.Equal(t, []string{"download-dir", "output"}, def.flagNames())
}

func TestLabelNamesTheSettingByItsSource(t *testing.T) {
	path := writeFile(t, "download_dir: ./music\n")
	tests := []struct {
		flags []string
		env   map[string]string
		want  string
	}{
		{want: "download_dir"},
		{env: map[string]string{PathEnv: path}, want: "download_dir in " + path},
		{env: map[string]string{"YAMDL_DOWNLOAD_DIR": "./env"}, want: "YAMDL_DOWNLOAD_DIR"},
		{flags: []string{"--output", "./flag"}, want: "--output"},
	}
	for _, tt := range tests {
		t.Chdir(t.TempDir())
		settings, err := Resolve(parseFlags(t, tt.flags...), env(tt.env))
		require.NoError(t, err)
		assert.Equal(t, tt.want, settings.Label("download_dir"))
	}
}
