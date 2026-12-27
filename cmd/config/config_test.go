package config_test

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"

	"github.com/JenswBE/dead-link-checker/cmd/config"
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
