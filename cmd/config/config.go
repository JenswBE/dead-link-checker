package config

import (
	"fmt"
	"html/template"
	"log/slog"
	"net/url"
	"path/filepath"
	"regexp"

	"github.com/adhocore/gronx"
	shoutrrrRouter "github.com/containrrr/shoutrrr/pkg/router"
	shoutrrrTypes "github.com/containrrr/shoutrrr/pkg/types"
	"github.com/mitchellh/mapstructure"
	"github.com/spf13/viper"

	"github.com/JenswBE/dead-link-checker/reports"
)

type RawConfig struct {
	LogLevel     string `mapstructure:"log_level"`
	Verbose      bool
	Cron         string
	HealthCheck  RawHealthCheck `mapstructure:"health_check"`
	Notifiers    []RawNotifier  `mapstructure:"notifiers"`
	IgnoredLinks []string       `mapstructure:"ignored_links"`
	Sites        []RawSiteConfig
}

type RawHealthCheck struct {
	URL string
}

type RawNotifier struct {
	Name         string
	URL          string
	TemplateName string `mapstructure:"template_name"`
	TemplateFile string `mapstructure:"template_file"`
}

type RawSiteConfig struct {
	URL          string
	IgnoredLinks []string `mapstructure:"ignored_links"`
	Notify       []string
}

type Config struct {
	RawConfig
	LogLevel     slog.Level
	HealthCheck  HealthCheck
	Notifiers    map[string]NotifierConfig
	IgnoredLinks []*regexp.Regexp
	Sites        []SiteConfig
}

type HealthCheck struct {
	URL *url.URL
}

type NotifierConfig struct {
	Notifier       shoutrrrTypes.Sender
	NotifierName   string
	TemplateName   string
	CustomTemplate *template.Template
}

type SiteConfig struct {
	URL          *url.URL
	IgnoredLinks []*regexp.Regexp
	Notify       []string
}

// ParseConfig tries to parse the provided config path into a DeLiC config object.
func ParseConfig(configPath string) (*Config, error) {
	viper.SetConfigFile(configPath)
	err := viper.ReadInConfig()
	if err != nil {
		return nil, fmt.Errorf("failed reading config file: %w", err)
	}

	// Bind ENV variables
	err = bindEnvs([]envBinding{{"log_level", "LOG_LEVEL"}, {"Verbose", "VERBOSE"}})
	if err != nil {
		return nil, err
	}

	// Unmarshal to Config struct
	var rawConfig RawConfig
	err = viper.Unmarshal(&rawConfig, viper.DecodeHook(mapstructure.StringToSliceHookFunc(",")))
	if err != nil {
		return nil, fmt.Errorf("unable to decode config into struct: %w", err)
	}

	// Validate and convert config
	config := Config{RawConfig: rawConfig}
	config.LogLevel, err = ParseLogLevel(rawConfig.LogLevel)
	if err != nil {
		return nil, err
	}
	if rawConfig.Verbose {
		config.LogLevel = slog.LevelDebug
	}
	if len(rawConfig.Sites) == 0 {
		return nil, ErrNoSitesDefined
	}
	if rawConfig.Cron != "" {
		gron := gronx.New()
		if !gron.IsValid(rawConfig.Cron) {
			return nil, InvalidCronSpecError{rawConfig.Cron}
		}
	}
	if rawConfig.HealthCheck.URL != "" {
		config.HealthCheck.URL, err = url.Parse(rawConfig.HealthCheck.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse health check URL '%s': %w", rawConfig.HealthCheck.URL, err)
		}
	}
	config.Notifiers = make(map[string]NotifierConfig, len(rawConfig.Notifiers))
	serviceRouter := &shoutrrrRouter.ServiceRouter{}
	for i, rawNotifier := range rawConfig.Notifiers {
		if rawNotifier.Name == "" {
			return nil, NotifierFieldMissingError{field: "name", index: i}
		}
		if rawNotifier.URL == "" {
			return nil, NotifierFieldMissingError{field: "url", index: i}
		}
		notifierService, err := serviceRouter.Locate(rawNotifier.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse url of notifier at index %d: %s: %w", i, rawNotifier.URL, err)
		}
		customTemplate, err := parseCustomTemplate(configPath, rawNotifier)
		if err != nil {
			return nil, err
		}
		config.Notifiers[rawNotifier.Name] = NotifierConfig{
			Notifier:       notifierService,
			NotifierName:   rawNotifier.Name,
			TemplateName:   rawNotifier.TemplateName,
			CustomTemplate: customTemplate,
		}
	}

	// Parse global ignored links
	config.IgnoredLinks, err = parseIgnoredLinks(rawConfig.IgnoredLinks, "global")
	if err != nil {
		return nil, err
	}

	config.Sites = make([]SiteConfig, 0, len(rawConfig.Sites))
	for _, rawSite := range rawConfig.Sites {
		// Create initial SiteConfig
		site := SiteConfig{
			URL:          nil,
			IgnoredLinks: make([]*regexp.Regexp, 0, len(rawSite.IgnoredLinks)),
			Notify:       rawSite.Notify,
		}

		// Parse URL
		site.URL, err = url.Parse(rawSite.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to parse site '%s': %w", site, err)
		}

		// Parse IgnoredLinks
		site.IgnoredLinks, err = parseIgnoredLinks(rawSite.IgnoredLinks, site.URL.String())
		if err != nil {
			return nil, err
		}

		// Validate Notify
		for _, notify := range rawSite.Notify {
			if _, ok := config.Notifiers[notify]; !ok {
				return nil, UnknownNotifierForSiteError{siteURL: site.URL.String(), notifier: notify}
			}
		}

		// Validation successful
		config.Sites = append(config.Sites, site)
	}
	return &config, nil
}

func parseCustomTemplate(configPath string, notifier RawNotifier) (*template.Template, error) {
	if notifier.TemplateFile == "" {
		return nil, nil
	}
	if notifier.TemplateName != "" {
		return nil, fmt.Errorf("template_name and template_file are mutually exclusive for notifier %q", notifier.Name)
	}

	path := notifier.TemplateFile
	if !filepath.IsAbs(path) {
		path = filepath.Join(filepath.Dir(configPath), path)
	}
	// Keep each file in a separate template set, even when file names match.
	tmpl, err := reports.NewTemplate(filepath.Base(path)).ParseFiles(path)
	if err != nil {
		return nil, fmt.Errorf("notifier %q: failed to load template file %q: %w", notifier.Name, path, err)
	}
	return tmpl, nil
}

// ParseLogLevel parses a case-insensitive log level. An empty string results in the default level INFO.
func ParseLogLevel(level string) (slog.Level, error) {
	var parsedLevel slog.Level
	if level == "" {
		return parsedLevel, nil
	}
	if err := parsedLevel.UnmarshalText([]byte(level)); err != nil {
		return parsedLevel, fmt.Errorf("failed to parse log level '%s': %w", level, err)
	}
	return parsedLevel, nil
}

type envBinding struct {
	configPath string
	envName    string
}

func bindEnvs(bindings []envBinding) error {
	for _, binding := range bindings {
		err := viper.BindEnv(binding.configPath, binding.envName)
		if err != nil {
			return fmt.Errorf("failed to bind env var %s to %s: %w", binding.envName, binding.configPath, err)
		}
	}
	return nil
}

func parseIgnoredLinks(links []string, site string) ([]*regexp.Regexp, error) {
	parsedLinks := make([]*regexp.Regexp, len(links))
	for i, link := range links {
		linkRegex, err := regexp.Compile(link)
		if err != nil {
			return nil, fmt.Errorf("failed to parse ignored link '%s' for site '%s': %w", link, site, err)
		}
		parsedLinks[i] = linkRegex
	}
	return parsedLinks, nil
}
