package config_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/JenswBE/dead-link-checker/cmd/config"
	"github.com/JenswBE/dead-link-checker/internal/report"
)

func TestParseConfigLogLevel(t *testing.T) {
	tests := map[string]struct {
		config  string
		env     map[string]string
		want    slog.Level
		wantErr bool
	}{
		"default":                    {want: slog.LevelInfo},
		"config":                     {config: "log_level: warn", want: slog.LevelWarn},
		"case-insensitive":           {config: "log_level: ERROR", want: slog.LevelError},
		"env overrides config":       {config: "log_level: warn", env: map[string]string{"LOG_LEVEL": "error"}, want: slog.LevelError},
		"verbose is alias for debug": {config: "verbose: true", want: slog.LevelDebug},
		"verbose env":                {env: map[string]string{"VERBOSE": "true"}, want: slog.LevelDebug},
		"verbose wins":               {config: "verbose: true\nlog_level: error", want: slog.LevelDebug},
		"invalid":                    {config: "log_level: loud", wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			viper.Reset()
			t.Setenv("LOG_LEVEL", "")
			t.Setenv("VERBOSE", "")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			path := filepath.Join(t.TempDir(), "config.yml")
			content := "sites:\n  - url: https://example.com\n" + tt.config + "\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			got, err := config.ParseConfig(path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got.LogLevel != tt.want {
				t.Errorf("LogLevel = %v, want %v", got.LogLevel, tt.want)
			}
		})
	}
}

func TestNotifierTemplates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yml")
	file := filepath.Join(dir, "report.tmpl")
	const content = `{{range $url, $report := .}}{{if hasPrefix $url "https://"}}{{$url}}: {{$report.Statistics.LinksCountTotal}}{{end}}{{end}}`
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.tmpl"), []byte("{{if}}"), 0o600); err != nil {
		t.Fatal(err)
	}

	const base = `sites:
  - url: https://example.com
    notify: [alerts]
notifiers:
  - name: alerts
    url: generic://example.com
`
	tests := map[string]struct {
		settings string
		builtIn  string
		wantErr  bool
	}{
		"built-in":      {settings: "template_name: technical_en", builtIn: "technical_en"},
		"relative path": {settings: "template_file: report.tmpl"},
		"absolute path": {settings: "template_file: " + file},
		"missing file":  {settings: "template_file: missing.tmpl", wantErr: true},
		"invalid file":  {settings: "template_file: bad.tmpl", wantErr: true},
		"conflict":      {settings: "template_file: report.tmpl\n    template_name: technical_en", wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			viper.Reset()
			t.Cleanup(viper.Reset)
			if err := os.WriteFile(path, []byte(base+"    "+tt.settings+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.ParseConfig(path)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "alerts") {
					t.Fatalf("expected an error identifying the notifier, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			notifier := cfg.Notifiers["alerts"]
			if tt.builtIn != "" {
				if notifier.TemplateName != tt.builtIn || notifier.CustomTemplate != nil {
					t.Fatalf("expected the built-in %s template", tt.builtIn)
				}
				return
			}
			if notifier.CustomTemplate == nil {
				t.Fatal("custom template was not loaded")
			}
			data := map[string]report.Report{
				"https://example.com/?a=1&b=2": {Statistics: report.Statistics{LinksCountTotal: 3}},
			}
			var output strings.Builder
			if err := notifier.CustomTemplate.Execute(&output, data); err != nil {
				t.Fatal(err)
			}
			if got := output.String(); got != "https://example.com/?a=1&amp;b=2: 3" {
				t.Errorf("unexpected report %q", got)
			}
		})
	}
}
