package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Config stores user preferences and provider authentication credentials.
type Config struct {
	DefaultProvider string            `json:"default_provider"`
	DashboardPort   int               `json:"dashboard_port"`
	Tokens          map[string]string `json:"tokens"`
	CustomBinPaths  map[string]string `json:"custom_bin_paths"`
	mu              sync.RWMutex
	path            string
}

// DefaultDir returns the OmniTunnel data directory (~/.omnitunnel or OMNITUNNEL_HOME).
func DefaultDir() string {
	if env := os.Getenv("OMNITUNNEL_HOME"); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".omnitunnel"
	}
	return filepath.Join(home, ".omnitunnel")
}

// BinDir returns the directory where auto-downloaded provider binaries are stored.
func BinDir() string {
	return filepath.Join(DefaultDir(), "bin")
}

// Load reads configuration from disk or returns sensible defaults.
func Load() (*Config, error) {
	dir := DefaultDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(BinDir(), 0755); err != nil {
		return nil, err
	}

	cfgPath := filepath.Join(dir, "config.json")
	cfg := &Config{
		DefaultProvider: "cloudflared",
		DashboardPort:   4040,
		Tokens:          make(map[string]string),
		CustomBinPaths:  make(map[string]string),
		path:            cfgPath,
	}

	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}

	if err := json.Unmarshal(data, cfg); err != nil {
		return cfg, err
	}
	if cfg.Tokens == nil {
		cfg.Tokens = make(map[string]string)
	}
	if cfg.CustomBinPaths == nil {
		cfg.CustomBinPaths = make(map[string]string)
	}
	if cfg.DashboardPort == 0 {
		cfg.DashboardPort = 4040
	}
	cfg.path = cfgPath
	return cfg, nil
}

// Save persists the configuration to disk.
func (c *Config) Save() error {
	c.mu.RLock()
	defer c.mu.RUnlock()

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, data, 0600)
}

// SetToken stores a token for a provider (e.g. "ngrok", "cloudflared", "pinggy").
func (c *Config) SetToken(provider, token string) error {
	c.mu.Lock()
	if token == "" {
		delete(c.Tokens, provider)
	} else {
		c.Tokens[provider] = token
	}
	c.mu.Unlock()
	return c.Save()
}

// GetToken retrieves a stored token for a provider.
func (c *Config) GetToken(provider string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Tokens[provider]
}

// SetBinPath stores a custom binary path for a provider.
func (c *Config) SetBinPath(provider, binPath string) error {
	c.mu.Lock()
	if binPath == "" {
		delete(c.CustomBinPaths, provider)
	} else {
		c.CustomBinPaths[provider] = binPath
	}
	c.mu.Unlock()
	return c.Save()
}

// GetBinPath returns a custom binary path if configured.
func (c *Config) GetBinPath(provider string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.CustomBinPaths[provider]
}
