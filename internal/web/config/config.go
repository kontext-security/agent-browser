// Package config provides configuration structures for the web server.
package config

import (
	"github.com/co-browser/agent-browser/internal/log"
	"go.uber.org/fx"
)

// ServerConfig holds the configuration for the HTTP server
type ServerConfig struct {
	Address string `json:"address" default:":8080"`
}

// ClientConfig holds the configuration for the API client
type ClientConfig struct {
	BaseURL       string `json:"base_url" default:"http://localhost:8080"`
	TimeoutSec    int    `json:"timeout_sec" default:"10"`
	MaxRetries    int    `json:"max_retries" default:"3"`
	RetryDelaySec int    `json:"retry_delay_sec" default:"1"`
}

// ConfigParams contains the parameters needed for configuration
type ConfigParams struct {
	fx.In

	Logger log.Logger
}

// ConfigResult contains the configuration output
type ConfigResult struct {
	fx.Out

	ServerConfig ServerConfig
	ClientConfig ClientConfig
}

// NewConfig creates a new web configuration
func NewConfig(p ConfigParams) (ConfigResult, error) {
	serverConfig := ServerConfig{
		Address: ":8080",
	}

	clientConfig := ClientConfig{
		BaseURL:       "http://localhost:8080",
		TimeoutSec:    10,
		MaxRetries:    3,
		RetryDelaySec: 1,
	}

	p.Logger.Info().
		Str("address", serverConfig.Address).
		Str("base_url", clientConfig.BaseURL).
		Msg("Web configuration loaded")

	return ConfigResult{
		ServerConfig: serverConfig,
		ClientConfig: clientConfig,
	}, nil
}
