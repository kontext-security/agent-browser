// Package web provides the web server setup and HTTP utilities.
package web

import (
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/client"
	"github.com/co-browser/agent-browser/internal/web/config"
	"go.uber.org/fx"
)

// ClientParams contains the parameters needed for client creation
type ClientParams struct {
	fx.In

	Config config.ClientConfig
	Logger log.Logger
}

// NewClient creates a new API client
func NewClient(p ClientParams) *client.Client {
	return client.NewClient(p.Config, p.Logger)
}
