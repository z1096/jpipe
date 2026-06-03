package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the daemon's runtime configuration, loaded from YAML.
type Config struct {
	Port        int                       `yaml:"port"`
	Bind        string                    `yaml:"bind"`
	Jumpservers map[string]JumpserverConf `yaml:"jumpservers"`
	Session     SessionConf               `yaml:"session"`
}

type JumpserverConf struct {
	SSHAlias   string `yaml:"ssh_alias"`
	MenuPrompt string `yaml:"menu_prompt"`
}

// SessionConf controls the session pool. Durations are decoded from raw
// integer seconds in the YAML (see UnmarshalYAML below).
type SessionConf struct {
	IdleTimeout        time.Duration
	MaxConcurrent      int
	SpawnTimeout       time.Duration
	ExecTimeoutDefault time.Duration
	OutputMaxBytes     int64
}

// rawSessionConf mirrors SessionConf but with integer-second fields so
// YAML can decode them naturally.
type rawSessionConf struct {
	IdleTimeoutSec        int   `yaml:"idle_timeout_sec"`
	MaxConcurrent         int   `yaml:"max_concurrent"`
	SpawnTimeoutSec       int   `yaml:"spawn_timeout_sec"`
	ExecTimeoutDefaultSec int   `yaml:"exec_timeout_default_sec"`
	OutputMaxBytes        int64 `yaml:"output_max_bytes"`
}

// UnmarshalYAML decodes the raw form and converts seconds to Duration.
func (s *SessionConf) UnmarshalYAML(node *yaml.Node) error {
	var r rawSessionConf
	if err := node.Decode(&r); err != nil {
		return err
	}
	s.IdleTimeout = time.Duration(r.IdleTimeoutSec) * time.Second
	s.MaxConcurrent = r.MaxConcurrent
	s.SpawnTimeout = time.Duration(r.SpawnTimeoutSec) * time.Second
	s.ExecTimeoutDefault = time.Duration(r.ExecTimeoutDefaultSec) * time.Second
	s.OutputMaxBytes = r.OutputMaxBytes
	return nil
}

const (
	defaultPort           = 9080
	defaultBind           = "127.0.0.1"
	defaultIdleTimeout    = 5 * time.Minute
	defaultMaxConcurrent  = 10
	defaultSpawnTimeout   = 30 * time.Second
	defaultExecTimeout    = 60 * time.Second
	defaultOutputMaxBytes = 10 * 1024 * 1024 // 10 MiB
)

// Load reads YAML at path, applies defaults, and validates.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: read %s: %w", path, err)
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("config: parse %s: %w", path, err)
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.Port == 0 {
		c.Port = defaultPort
	}
	if c.Bind == "" {
		c.Bind = defaultBind
	}
	if c.Session.IdleTimeout == 0 {
		c.Session.IdleTimeout = defaultIdleTimeout
	}
	if c.Session.MaxConcurrent == 0 {
		c.Session.MaxConcurrent = defaultMaxConcurrent
	}
	if c.Session.SpawnTimeout == 0 {
		c.Session.SpawnTimeout = defaultSpawnTimeout
	}
	if c.Session.ExecTimeoutDefault == 0 {
		c.Session.ExecTimeoutDefault = defaultExecTimeout
	}
	if c.Session.OutputMaxBytes == 0 {
		c.Session.OutputMaxBytes = defaultOutputMaxBytes
	}
}

func (c *Config) validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("config: port out of range: %d", c.Port)
	}
	if len(c.Jumpservers) == 0 {
		return fmt.Errorf("config: at least one jumpserver must be defined")
	}
	for name, js := range c.Jumpservers {
		if js.SSHAlias == "" {
			return fmt.Errorf("config: jumpserver %q: ssh_alias is required", name)
		}
		if js.MenuPrompt == "" {
			return fmt.Errorf("config: jumpserver %q: menu_prompt is required", name)
		}
	}
	return nil
}
