package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultHTTPAddr        = ":9090"
	defaultScrapeInterval  = 15 * time.Second
	defaultScrapeTimeout   = 5 * time.Second
	defaultRetentionPeriod = 7 * 24 * time.Hour
)

// Config is the server configuration loaded from YAML and environment variables.
type Config struct {
	HTTP     HTTPConfig     `yaml:"http"`
	Database DatabaseConfig `yaml:"database"`
	Scrape   ScrapeConfig   `yaml:"scrape"`
	Storage  StorageConfig  `yaml:"storage"`
	Rules    RulesConfig    `yaml:"rules"`
	SMTP     SMTPConfig     `yaml:"smtp"`
}

type HTTPConfig struct {
	Addr string `yaml:"addr"`
}

type DatabaseConfig struct {
	URL string `yaml:"url"`
}

type ScrapeConfig struct {
	Interval Duration       `yaml:"interval"`
	Timeout  Duration       `yaml:"timeout"`
	Targets  []ScrapeTarget `yaml:"targets"`
}

type ScrapeTarget struct {
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

type StorageConfig struct {
	Retention Duration `yaml:"retention"`
}

type RulesConfig struct {
	Interval Duration `yaml:"interval"`
}

type SMTPConfig struct {
	Host           string   `yaml:"host"`
	Port           int      `yaml:"port"`
	Username       string   `yaml:"username"`
	Password       string   `yaml:"-"`
	From           string   `yaml:"from"`
	To             string   `yaml:"to"`
	RateLimitEvery Duration `yaml:"rate_limit_every"`
}

// Duration wraps time.Duration to support YAML values like "15s".
type Duration struct {
	time.Duration
}

func Load(path string) (Config, error) {
	cfg := defaultConfig()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config: %w", err)
		}
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config: %w", err)
		}
	}

	applyEnv(&cfg)
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (cfg Config) Validate() error {
	if cfg.HTTP.Addr == "" {
		return errors.New("http.addr is required")
	}
	if cfg.Database.URL == "" {
		return errors.New("database.url is required; set DATABASE_URL or database.url")
	}
	if cfg.Scrape.Interval.Duration <= 0 {
		return errors.New("scrape.interval must be positive")
	}
	if cfg.Scrape.Timeout.Duration <= 0 {
		return errors.New("scrape.timeout must be positive")
	}
	for i, target := range cfg.Scrape.Targets {
		if target.Name == "" {
			return fmt.Errorf("scrape.targets[%d].name is required", i)
		}
		if target.URL == "" {
			return fmt.Errorf("scrape.targets[%d].url is required", i)
		}
	}
	if cfg.Storage.Retention.Duration <= 0 {
		return errors.New("storage.retention must be positive")
	}
	return nil
}

func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode && value.Tag == "!!int" {
		seconds, err := strconv.Atoi(value.Value)
		if err != nil {
			return err
		}
		d.Duration = time.Duration(seconds) * time.Second
		return nil
	}

	parsed, err := time.ParseDuration(value.Value)
	if err != nil {
		return err
	}
	d.Duration = parsed
	return nil
}

func (d Duration) MarshalYAML() (any, error) {
	return d.String(), nil
}

func defaultConfig() Config {
	return Config{
		HTTP: HTTPConfig{Addr: defaultHTTPAddr},
		Scrape: ScrapeConfig{
			Interval: Duration{Duration: defaultScrapeInterval},
			Timeout:  Duration{Duration: defaultScrapeTimeout},
		},
		Storage: StorageConfig{Retention: Duration{Duration: defaultRetentionPeriod}},
		Rules:   RulesConfig{Interval: Duration{Duration: 30 * time.Second}},
	}
}

func applyEnv(cfg *Config) {
	if value := os.Getenv("HTTP_ADDR"); value != "" {
		cfg.HTTP.Addr = value
	}
	if value := os.Getenv("DATABASE_URL"); value != "" {
		cfg.Database.URL = value
	}
	if value := os.Getenv("SMTP_PASSWORD"); value != "" {
		cfg.SMTP.Password = value
	}
}
