package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Server    ServerConfig              `yaml:"server" mapstructure:"server"`
	Log       LogConfig                 `yaml:"log" mapstructure:"log"`
	Usage     UsageConfig               `yaml:"usage" mapstructure:"usage"`
	Aliases   map[string]string         `yaml:"aliases" mapstructure:"aliases"`
	Providers map[string]ProviderConfig `yaml:"providers" mapstructure:"providers"`

	configPath string // set by Load, used by Save
}

type ServerConfig struct {
	Host                  string `yaml:"host" mapstructure:"host"`
	Port                  int    `yaml:"port" mapstructure:"port"`
	MaxConcurrentRequests int    `yaml:"max_concurrent_requests" mapstructure:"max_concurrent_requests"`
}

type LogConfig struct {
	Level  string `yaml:"level" mapstructure:"level"`
	File   string `yaml:"file" mapstructure:"file"`
	Prompt bool   `yaml:"prompt" mapstructure:"prompt"`
}

type UsageConfig struct {
	Enabled bool   `yaml:"enabled" mapstructure:"enabled"`
	File    string `yaml:"file" mapstructure:"file"`
}

type ProviderConfig struct {
	Type                  string            `yaml:"type" mapstructure:"type"`
	BaseURL               string            `yaml:"base_url" mapstructure:"base_url"`
	APIKey                string            `yaml:"api_key" mapstructure:"api_key"`
	ResolvedAPIKey        string            `yaml:"-" mapstructure:"-"`
	Proxy                 ProxyConfig       `yaml:"proxy" mapstructure:"proxy"`
	MaxConcurrentRequests int               `yaml:"max_concurrent_requests" mapstructure:"max_concurrent_requests"`
	Headers               map[string]string `yaml:"headers" mapstructure:"headers"`
}

type ProxyConfig struct {
	Enabled bool   `yaml:"enabled" mapstructure:"enabled"`
	URL     string `yaml:"url" mapstructure:"url"`
}

var envRefPattern = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

func DefaultPath() string {
	return filepath.Join(HomeDir(), ".ccp", "config.yaml")
}

// Load reads config via viper and returns a fully resolved Config.
func Load(path string) (*Config, error) {
	cfg, err := LoadUnresolved(path)
	if err != nil {
		return nil, err
	}
	if err := cfg.Resolve(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// LoadUnresolved reads the config file without resolving env vars in api_key.
func LoadUnresolved(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath()
	}
	path = ExpandPath(path)

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("parse config: %s", err)
	}
	cfg.configPath = path
	cfg.ApplyDefaults()
	return &cfg, nil
}

// NewViper returns a viper instance configured for watching the given config file.
// Use this when you need WatchConfig / OnConfigChange.
func NewViper(path string) (*viper.Viper, error) {
	if path == "" {
		path = DefaultPath()
	}
	path = ExpandPath(path)

	v := viper.New()
	v.SetConfigFile(path)
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}
	return v, nil
}

func (c *Config) ConfigPath() string { return c.configPath }

// Save writes the config to the file it was loaded from.
func (c *Config) Save() error {
	if c.configPath == "" {
		return fmt.Errorf("config has no file path")
	}
	return c.Write(c.configPath)
}

// Marshal marshals the Config to YAML.
func (c *Config) Marshal() ([]byte, error) {
	return yaml.Marshal(c)
}

// Write writes the Config to the given path, creating parent dirs if needed.
func (c *Config) Write(path string) error {
	data, err := c.Marshal()
	if err != nil {
		return err
	}
	expanded := ExpandPath(path)
	if err := os.MkdirAll(filepath.Dir(expanded), 0700); err != nil {
		return err
	}
	return os.WriteFile(expanded, data, 0600)
}

func (c *Config) ApplyDefaults() {
	if c.Server.Host == "" {
		c.Server.Host = "127.0.0.1"
	}
	if c.Server.Port == 0 {
		c.Server.Port = 8787
	}
	if c.Server.MaxConcurrentRequests == 0 {
		c.Server.MaxConcurrentRequests = 64
	}
	if c.Log.Level == "" {
		c.Log.Level = "info"
	}
	if c.Log.File == "" {
		c.Log.File = filepath.Join(HomeDir(), ".ccp", "logs", "ccp.log")
	}
	c.Log.File = ExpandPath(c.Log.File)
	if c.Usage.File == "" {
		c.Usage.File = filepath.Join(HomeDir(), ".ccp", "logs", "usage.jsonl")
	}
	c.Usage.File = ExpandPath(c.Usage.File)
	if c.Aliases == nil {
		c.Aliases = map[string]string{}
	}
	if c.Providers == nil {
		c.Providers = map[string]ProviderConfig{}
	}
}

func (c *Config) Resolve() error {
	c.ApplyDefaults()
	for name, provider := range c.Providers {
		provider.Type = strings.TrimSpace(provider.Type)
		provider.BaseURL = strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/")
		provider.APIKey = strings.TrimSpace(provider.APIKey)
		provider.Proxy.URL = strings.TrimSpace(provider.Proxy.URL)
		if provider.Type == "" {
			return fmt.Errorf("provider %q missing type", name)
		}
		if provider.BaseURL == "" {
			return fmt.Errorf("provider %q missing base_url", name)
		}
		if provider.Proxy.Enabled && provider.Proxy.URL == "" {
			return fmt.Errorf("provider %q proxy.url is required when proxy.enabled is true", name)
		}
		if provider.MaxConcurrentRequests == 0 {
			provider.MaxConcurrentRequests = 16
		}
		if provider.MaxConcurrentRequests < 0 {
			return fmt.Errorf("provider %q max_concurrent_requests must be >= 0", name)
		}
		key, err := resolveAPIKey(provider.APIKey)
		if err != nil {
			return fmt.Errorf("provider %q api_key: %w", name, err)
		}
		provider.ResolvedAPIKey = key
		c.Providers[name] = provider
	}
	return nil
}

func ExpandPath(path string) string {
	if path == "" {
		return ""
	}
	if path == "~" {
		return HomeDir()
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		return filepath.Join(HomeDir(), path[2:])
	}
	return path
}

func MaskSecret(secret string) string {
	if len(secret) <= 8 {
		return strings.Repeat("*", len(secret))
	}
	return secret[:4] + "..." + secret[len(secret)-4:]
}

func resolveAPIKey(value string) (string, error) {
	if value == "" {
		return "", errors.New("missing value")
	}
	if match := envRefPattern.FindStringSubmatch(value); match != nil {
		key := os.Getenv(match[1])
		if key == "" {
			return "", fmt.Errorf("environment variable %s is empty or unset", match[1])
		}
		return key, nil
	}
	return value, nil
}

func HomeDir() string {
	if runtime.GOOS == "windows" {
		if home := os.Getenv("USERPROFILE"); home != "" {
			return home
		}
	}
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if dir, err := os.UserHomeDir(); err == nil {
		return dir
	}
	return "."
}
