package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/adhocore/gronx/pkg/tasker"
	flag "github.com/spf13/pflag"

	"github.com/JenswBE/dead-link-checker/cmd/config"
	"github.com/JenswBE/dead-link-checker/internal"
)

func main() {
	// Parse flags
	verbose := flag.BoolP("verbose", "v", false,
		"Enables verbose output. Alias for --log-level=debug.")
	logLevelFlag := flag.StringP("log-level", "l", "",
		"Log level: debug, info, warn or error. Overrides config option and env var. (default info)")
	configPath := flag.StringP("config", "c", "./config.yml", "Path to the config file")
	printJSON := flag.Bool("json", false, "Print all site reports as JSON to stdout")
	runNow := flag.Bool("now", false, "Overrides cron and forces an immediate check")
	flag.Parse()

	// Setup logging
	logLevel := &slog.LevelVar{}
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel})
	slog.SetDefault(slog.New(handler))

	// Parse config
	delicConfig, err := config.ParseConfig(*configPath)
	if err != nil {
		slogFatal("Failed to parse config", "error", err)
	}

	// Set log level, flags take precedence over config
	logLevel.Set(delicConfig.LogLevel)
	if *logLevelFlag != "" {
		level, err := config.ParseLogLevel(*logLevelFlag)
		if err != nil {
			slogFatal("Invalid value for flag --log-level", "error", err)
		}
		logLevel.Set(level)
	}
	if *verbose {
		logLevel.Set(slog.LevelDebug)
	}
	slog.Debug("Debug logging enabled")
	if delicConfig.HealthCheck.URL == nil {
		slog.Info("No health check URL found, disabling health check calling.")
	}

	// Create manager
	manager := internal.NewManager()

	// Run DeLiC
	if delicConfig.Cron == "" || *runNow {
		// Run once
		if err = runDeLiC(context.Background(), manager, delicConfig, *printJSON); err != nil {
			slogFatal("Error while running DeLiC", "error", err)
		}
	} else {
		// Run at cron interval
		slog.Info("DeLiC started with cron", "spec", delicConfig.Cron)
		tasker.
			New(tasker.Option{Verbose: logLevel.Level() <= slog.LevelDebug}).
			Task(delicConfig.Cron, newDeLiCTask(manager, delicConfig, *printJSON)).
			Run()
	}
}

func runDeLiC(ctx context.Context, manager *internal.Manager, delicConfig *config.Config, printJSON bool) error {
	// Run manager
	reports := manager.Run(ctx, delicConfig)

	// Print JSON results if enabled
	if printJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "    ")
		if err := encoder.Encode(reports); err != nil {
			// Both log and return error to have correct severity in logs
			slog.Error("Failed to print reports as JSON to stdout", "error", err)
			return fmt.Errorf("failed to print reports as JSON to stdout: %w", err)
		}
	}
	return nil
}

func slogFatal(msg string, args ...any) {
	slog.Error(msg, args...)
	os.Exit(1)
}

func newDeLiCTask(manager *internal.Manager, delicConfig *config.Config, printJSON bool) tasker.TaskFunc {
	return func(ctx context.Context) (int, error) {
		if err := runDeLiC(ctx, manager, delicConfig, printJSON); err != nil {
			return 1, err
		}
		return 0, nil
	}
}
