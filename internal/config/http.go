package config

import (
	"errors"
	"fmt"
	"strings"
)

// HTTPConfig controls the HTTP server bind address.
type HTTPConfig struct {
	Enabled *bool  `toml:"enabled,omitempty"`
	Host    string `toml:"host"`
	Port    int    `toml:"port"`
}

// TCPEnabled keeps the local listener on for configurations that omit the switch.
func (c HTTPConfig) TCPEnabled() bool { return c.Enabled == nil || *c.Enabled }

// Endpoint returns the active TCP address. The socket remains available without a listener.
func (c HTTPConfig) Endpoint(port int) (string, int) {
	if !c.TCPEnabled() {
		return "", 0
	}
	if port <= 0 {
		port = c.Port
	}
	return strings.TrimSpace(c.Host), port
}

// Validate ensures the HTTP bind settings are valid.
func (c HTTPConfig) Validate() error {
	if strings.TrimSpace(c.Host) == "" {
		return errors.New("http.host is required")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("http.port must be between 1 and 65535: %d", c.Port)
	}
	return nil
}
