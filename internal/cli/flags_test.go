package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"ya-music/internal/config"
	"ya-music/ya"
)

// TestMain keeps the developer's own YAMDL_* variables out of the tests.
func TestMain(m *testing.M) {
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "YAMDL_") {
			_ = os.Unsetenv(name)
		}
	}
	os.Exit(m.Run())
}

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	return writeInputFile(t, "yamdl.yaml", content)
}

func writeInputFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

var downloadArgs = []string{"--token", "abc123", "--link", "https://music.yandex.ru/album/123"}

func withDownloadArgs(extra ...string) []string {
	return append(append([]string(nil), downloadArgs...), extra...)
}

func TestParseTUIOptionsRejectsPositionalArgs(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseTUIOptions([]string{"download"}, &stderr)
	if parsed.proceed || parsed.exitCode != 2 {
		t.Fatalf("proceed = %v, exit code = %d, want 2, stderr: %s", parsed.proceed, parsed.exitCode, stderr.String())
	}
	if !strings.Contains(stderr.String(), "unexpected command; use 'yamdl download --help' for batch downloads") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestParseTUIOptionsAcceptsTheSameSettingFlagsAsDownload(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseTUIOptions([]string{
		"--timeout", "30", "--skip-cover", "--format", "flac", "--download-dir", "./music",
	}, &stderr)
	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	settings := parsed.options
	if settings.Timeout != 30 || !settings.SkipCover || settings.Format != ya.AudioFormatFLAC || settings.DownloadDir != "./music" {
		t.Fatalf("unexpected settings: %#v", settings)
	}
}

func TestParseOptionsRejectNegativeTimeout(t *testing.T) {
	for name, parse := range map[string]func(*bytes.Buffer) (bool, int){
		"tui": func(stderr *bytes.Buffer) (bool, int) {
			parsed := parseTUIOptions([]string{"--timeout", "-1"}, stderr)
			return parsed.proceed, parsed.exitCode
		},
		"download": func(stderr *bytes.Buffer) (bool, int) {
			parsed := parseDownloadOptions(withDownloadArgs("--timeout", "-1"), stderr)
			return parsed.proceed, parsed.exitCode
		},
	} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			if proceed, code := parse(&stderr); proceed || code != 2 {
				t.Fatalf("proceed = %v, exit code = %d, stderr: %s", proceed, code, stderr.String())
			}
			if !strings.Contains(stderr.String(), "invalid --timeout value: must be >= 0 seconds") {
				t.Fatalf("stderr = %q", stderr.String())
			}
		})
	}
}

func TestParseDownloadOptionsAcceptsCurrentDownloadFlags(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseDownloadOptions([]string{
		"--token", "  abc123  ",
		"--link", "  https://music.yandex.ru/album/123  ",
		"--format", "FLAC",
		"--output", "./music",
		"--timeout", "180",
		"--proxy", "socks5://127.0.0.1:1080",
		"--skip-cover",
	}, &stderr)

	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	options := parsed.options
	if options.token != "abc123" || len(options.links) != 1 || options.links[0].url != "https://music.yandex.ru/album/123" {
		t.Fatalf("unexpected required options: %#v", options)
	}
	settings := options.settings
	if settings.Format != ya.AudioFormatFLAC || settings.DownloadDir != "./music" || settings.Timeout != 180 || !settings.SkipCover {
		t.Fatalf("unexpected settings: %#v", settings)
	}
	if settings.ProxyURL == nil || settings.ProxyURL.String() != "socks5://127.0.0.1:1080" {
		t.Fatalf("proxyURL = %v", settings.ProxyURL)
	}
	if got := settings.Source("download_dir"); got != (config.Source{Kind: config.SourceFlag, Name: "--output"}) {
		t.Fatalf("download_dir source = %v", got)
	}
}

func TestParseDownloadOptionsTrimsProxyValue(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseDownloadOptions(withDownloadArgs("--proxy", "  http://127.0.0.1  "), &stderr)

	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	if parsed.options.settings.ProxyURL == nil || parsed.options.settings.ProxyURL.Host != "127.0.0.1:80" {
		t.Fatalf("proxyURL = %v, want trimmed value with default port filled in", parsed.options.settings.ProxyURL)
	}
}

func TestParseTUIOptionsHandlesProxy(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseTUIOptions([]string{"--proxy", "socks5://127.0.0.1:1080"}, &stderr)
	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	if parsed.options.ProxyURL == nil || parsed.options.ProxyURL.Host != "127.0.0.1:1080" {
		t.Fatalf("proxyURL = %v", parsed.options.ProxyURL)
	}

	stderr.Reset()
	parsed = parseTUIOptions([]string{"--proxy", "ftp://127.0.0.1"}, &stderr)
	if parsed.proceed || parsed.exitCode != 2 {
		t.Fatalf("invalid proxy: proceed = %v, exit code = %d, want exit 2", parsed.proceed, parsed.exitCode)
	}
}

func TestParseDownloadOptionsRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		wantContains string
	}{
		{name: "missing --token", args: []string{"--link", "https://music.yandex.ru/album/123"}},
		{name: "missing sources", args: []string{"--token", "abc123"}, wantContains: "--link or --file is required"},
		{name: "empty middle --link", args: withDownloadArgs("--link", "  ", "--link=music.yandex.ru/album/1"), wantContains: "--link 2"},
		{name: "invalid --format", args: withDownloadArgs("--format", "aac")},
		{name: "negative --timeout", args: withDownloadArgs("--timeout", "-1")},
		{name: "non-numeric --timeout", args: withDownloadArgs("--timeout", "soon")},
		{name: "blank --output", args: withDownloadArgs("--output", " ")},
		{
			name:         "proxy with unsupported scheme",
			args:         withDownloadArgs("--proxy", "ftp://127.0.0.1:21"),
			wantContains: "invalid --proxy value",
		},
		{
			name:         "proxy without host",
			args:         withDownloadArgs("--proxy", "http://"),
			wantContains: "invalid --proxy value",
		},
		{
			name:         "proxy with a path",
			args:         withDownloadArgs("--proxy", "http://proxy.local/path"),
			wantContains: "invalid --proxy value",
		},
		{
			name:         "proxy port out of range",
			args:         withDownloadArgs("--proxy", "http://127.0.0.1:99999"),
			wantContains: "invalid --proxy value",
		},
		{
			name:         "proxy credentials with an invalid character",
			args:         withDownloadArgs("--proxy", "http://user:sec ret@proxy.local"),
			wantContains: "invalid --proxy value",
		},
	}

	for _, tt := range tests {
		var stderr bytes.Buffer
		parsed := parseDownloadOptions(tt.args, &stderr)
		if parsed.proceed || parsed.exitCode != 2 {
			t.Fatalf("%s: proceed = %v, exit code = %d, stderr: %s", tt.name, parsed.proceed, parsed.exitCode, stderr.String())
		}
		if tt.wantContains != "" && !strings.Contains(stderr.String(), tt.wantContains) {
			t.Fatalf("%s: stderr = %q, want %q", tt.name, stderr.String(), tt.wantContains)
		}
		if strings.Contains(stderr.String(), "sec ret") {
			t.Fatalf("%s: stderr leaks credentials: %q", tt.name, stderr.String())
		}
	}
}

func TestDownloadRejectsInvalidLinksFileBeforePreflight(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"mixed", []string{"--file=", "--link", "music.yandex.ru/album/3"}, "--link and --file cannot be used together"},
		{"repeated", []string{"--file", dir, "--file", dir}, "--file can only be specified once"},
		{"no path", []string{"--file="}, "--file requires a path"},
		{"missing", []string{"--file", filepath.Join(dir, "TOKEN")}, "--file does not exist"},
		{"directory", []string{"--file", dir}, "--file must be a readable regular file"},
		{"blank", []string{"--file", writeInputFile(t, "links.txt", "\n \r\n\t")}, "--file contains no links"},
		{"encoding", []string{"--file", writeInputFile(t, "links.txt", "\nTOKEN\xff")}, "--file line 2: invalid UTF-8"},
		{"NUL", []string{"--file", writeInputFile(t, "links.txt", "\nmusic.yandex.ru/album/3?x=\x00")}, "--file line 2: invalid Yandex Music URL"},
		{"escape", []string{"--file", writeInputFile(t, "links.txt", "music.yandex.ru/album/3?x=\x1b[2J")}, "--file line 1: invalid Yandex Music URL"},
		{"two URLs on one line", []string{"--file", writeInputFile(t, "links.txt", "\nmusic.yandex.ru/album/3?x=1 music.yandex.ru/album/4")}, "--file line 2: invalid Yandex Music URL"},
		{"invalid URL", []string{"--file", writeInputFile(t, "links.txt", "music.yandex.ru/album/3\r\n\nhttps://example.invalid/?token=TOKEN")}, "--file line 3: invalid Yandex Music URL"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			parsed := parseDownloadOptions(append([]string{"--token", "TOKEN"}, tt.args...), &stderr)
			if parsed.proceed || parsed.exitCode != 2 || stderr.String() != tt.want+"\n" {
				t.Fatalf("proceed = %v, exit code = %d, stderr = %q", parsed.proceed, parsed.exitCode, stderr.String())
			}
		})
	}
}

func TestParseDownloadOptionsRejectsPositionalArgs(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseDownloadOptions(withDownloadArgs("extra"), &stderr)
	if parsed.proceed || parsed.exitCode != 2 {
		t.Fatalf("proceed = %v, exit code = %d, stderr: %s", parsed.proceed, parsed.exitCode, stderr.String())
	}
}

func TestParseDownloadOptionsDownloadDirFromEnvAndFlag(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"environment variable", downloadArgs, "/env/download/path"},
		{"flag overrides environment", withDownloadArgs("--output", "/flag/download/path"), "/flag/download/path"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("YAMDL_DOWNLOAD_DIR", "/env/download/path")

			var stderr bytes.Buffer
			parsed := parseDownloadOptions(tt.args, &stderr)

			if !parsed.proceed {
				t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
			}
			if parsed.options.settings.DownloadDir != tt.want {
				t.Fatalf("download dir = %q, want %q", parsed.options.settings.DownloadDir, tt.want)
			}
		})
	}
}

func TestParseDownloadOptionsAppliesConfigFileUnderEnvAndFlags(t *testing.T) {
	path := writeConfigFile(t, "format: flac\ndownload_dir: ./from-config\ntimeout: 30\nskip_cover: true\n")
	t.Setenv("YAMDL_TIMEOUT", "45")

	var stderr bytes.Buffer
	parsed := parseDownloadOptions(withDownloadArgs("--config", path, "--skip-cover=false"), &stderr)
	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	settings := parsed.options.settings
	if settings.Format != ya.AudioFormatFLAC || settings.DownloadDir != "./from-config" {
		t.Fatalf("config file values not applied: %#v", settings)
	}
	if settings.Timeout != 45 {
		t.Fatalf("timeout = %d, want the environment variable to win over the config file", settings.Timeout)
	}
	if settings.SkipCover {
		t.Fatal("skip_cover stayed true; --skip-cover=false must turn it off")
	}
	if settings.ConfigFile != path {
		t.Fatalf("config file = %q, want %q", settings.ConfigFile, path)
	}
}

func TestParseOptionsReportTheSourceOfAnInvalidSetting(t *testing.T) {
	t.Run("environment", func(t *testing.T) {
		t.Setenv("YAMDL_FORMAT", "aac")
		var stderr bytes.Buffer
		parsed := parseTUIOptions(nil, &stderr)
		if parsed.proceed || parsed.exitCode != 2 {
			t.Fatalf("proceed = %v, exit code = %d", parsed.proceed, parsed.exitCode)
		}
		if got, want := stderr.String(), "invalid YAMDL_FORMAT value: must be mp3 or flac\n"; got != want {
			t.Fatalf("stderr = %q, want %q", got, want)
		}
	})
	t.Run("config file", func(t *testing.T) {
		path := writeConfigFile(t, "formt: flac\n")
		var stderr bytes.Buffer
		parsed := parseDownloadOptions(withDownloadArgs("--config", path), &stderr)
		if parsed.proceed || parsed.exitCode != 2 {
			t.Fatalf("proceed = %v, exit code = %d", parsed.proceed, parsed.exitCode)
		}
		if !strings.Contains(stderr.String(), `unknown setting "formt" in `+path) {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})
	t.Run("missing explicit config file", func(t *testing.T) {
		t.Setenv("YAMDL_CONFIG", filepath.Join(t.TempDir(), "missing.yaml"))
		var stderr bytes.Buffer
		parsed := parseTUIOptions(nil, &stderr)
		if parsed.proceed || parsed.exitCode != 2 {
			t.Fatalf("proceed = %v, exit code = %d", parsed.proceed, parsed.exitCode)
		}
		if !strings.Contains(stderr.String(), "failed to read config file") {
			t.Fatalf("stderr = %q", stderr.String())
		}
	})
}

func TestParseDownloadOptionsRejectsConflictingDownloadDirFlags(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseDownloadOptions(withDownloadArgs("--output", "./a", "--download-dir", "./b"), &stderr)
	if parsed.proceed || parsed.exitCode != 2 {
		t.Fatalf("proceed = %v, exit code = %d", parsed.proceed, parsed.exitCode)
	}
	if !strings.Contains(stderr.String(), "--download-dir and --output set different values") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestParseDownloadOptionsAcceptsArtistLink(t *testing.T) {
	var stderr bytes.Buffer
	parsed := parseDownloadOptions([]string{
		"--token", "abc123",
		"--link", "https://music.yandex.ru/artist/170660",
	}, &stderr)
	if !parsed.proceed {
		t.Fatalf("expected proceed, exit code = %d, stderr: %s", parsed.exitCode, stderr.String())
	}
	if len(parsed.options.links) != 1 || parsed.options.links[0].url != "https://music.yandex.ru/artist/170660" {
		t.Fatalf("links = %v", parsed.options.links)
	}
}

func TestRunConfigPrintsEffectiveSettingsWithSources(t *testing.T) {
	path := writeConfigFile(t, "format: flac\nproxy: socks5://user:secret@127.0.0.1:1080\n")
	t.Setenv("YAMDL_DOWNLOAD_DIR", "/music")

	var stdout, stderr bytes.Buffer
	if code := runConfig([]string{"--config", path, "--timeout", "15"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	out := stdout.String()
	lines := map[string][]string{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			lines[fields[0]] = fields[1:]
		}
	}
	expect := map[string]string{
		"format":       "flac config " + path,
		"download_dir": "/music env YAMDL_DOWNLOAD_DIR",
		"concurrency":  "3 default",
		"timeout":      "15 flag --timeout",
		"skip_cover":   "false default",
		"proxy":        "socks5://user:***@127.0.0.1:1080 config " + path,
	}
	for key, want := range expect {
		if got := strings.Join(lines[key], " "); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if !strings.HasPrefix(out, "Config file: "+path+" (flag --config)\n") {
		t.Errorf("output does not start with the config file line: %q", out)
	}
	if strings.Contains(out, "secret") {
		t.Errorf("output leaks the proxy password: %q", out)
	}
}

func TestRunConfigWithoutConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := runConfig(nil, &stdout, &stderr); code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, stderr.String())
	}
	if !strings.HasPrefix(stdout.String(), "Config file: none (./yamdl.yaml not found)\n") {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "proxy") || !strings.Contains(stdout.String(), "none") {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunConfigRejectsPositionalArgs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := runConfig([]string{"show"}, &stdout, &stderr); code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "config does not accept positional arguments") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestInvalidConcurrencyStopsBeforeStartup(t *testing.T) {
	path := writeConfigFile(t, "concurrency: 1.5\n")
	for _, tt := range []struct {
		name string
		args []string
		env  string
		want string
	}{
		{"flag", append([]string{"download"}, withDownloadArgs("--concurrency", "0")...), "", "--concurrency value"},
		{"environment", nil, "9", "YAMDL_CONCURRENCY value"},
		{"file", []string{"config", "--config", path}, "", "concurrency value in " + path},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("YAMDL_CONCURRENCY", tt.env)
			var stdout, stderr bytes.Buffer
			code := Run(tt.args, &stdout, &stderr)
			if code != 2 || stdout.Len() != 0 || stderr.String() != "invalid "+tt.want+": must be an integer from 1 to 8\n" {
				t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
			}
		})
	}
}
