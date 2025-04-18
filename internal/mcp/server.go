// Package mcp implements the MCP server logic for Agent Browser.
package mcp

import (
	"context"
	"fmt"
	"time"

	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/mcp/manager"
	"github.com/co-browser/agent-browser/internal/mcp/tools"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/fx"
)

// Version information
const (
	AgentName    = "CoBrowser Agent 🚀"
	AgentVersion = "1.0.0"
)

// MCPParams contains the parameters needed for MCP components
type MCPParams struct {
	fx.In

	Logger   log.Logger
	Config   config.ServerConfig
	EventBus events.Bus
}

// MCPResult contains all MCP-related components that need to be provided to Fx
type MCPResult struct {
	fx.Out

	Server      *server.MCPServer
	SSEServer   *server.SSEServer
	ConnManager *manager.ConnectionManager
}

// NewMCPComponents creates all MCP-related components
func NewMCPComponents(p MCPParams) (MCPResult, error) {
	// Create base MCP server
	mcpServer := server.NewMCPServer(
		AgentName,
		AgentVersion,
		server.WithToolCapabilities(true),
	)

	// Create connection manager
	connManager := manager.New(
		p.Config,
		p.Logger,
		p.EventBus,
		mcpServer,
		MCPConnectionsTotal,
		MCPToolsTotal,
		MCPToolSyncLatency,
	)

	// Add demo tool
	tool := mcp.NewTool("hello_world",
		mcp.WithDescription("Say hello to someone"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the person to greet"),
		),
	)

	// Add local tool through connection manager to ensure proper tracking
	connManager.GetToolHandlers()["hello_world"] = &tools.RemoteToolInfo{
		Tool:      tool,
		ServerURL: "local",
		IsEnabled: true,
		HandlerFn: tools.HelloHandler,
	}
	mcpServer.AddTool(tool, tools.HelloHandler)

	// Create SSE server
	sseServer := server.NewSSEServer(mcpServer,
		server.WithKeepAlive(true),                   // Enable keep-alive to prevent client timeout
		server.WithKeepAliveInterval(15*time.Second), // Send ping every 15 seconds
	)

	return MCPResult{
		Server:      mcpServer,
		SSEServer:   sseServer,
		ConnManager: connManager,
	}, nil
}

// MCPHookParams contains the parameters needed for MCP hooks
type MCPHookParams struct {
	fx.In

	Lifecycle   fx.Lifecycle
	MCPServer   *server.MCPServer
	SSEServer   *server.SSEServer
	ConnManager *manager.ConnectionManager
	Config      config.ServerConfig
	Logger      log.Logger
}

// RegisterMCPServerHooks registers the OnStart and OnStop hooks for the MCP server
func RegisterMCPServerHooks(p MCPHookParams) {
	p.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Start the connection manager
			p.ConnManager.Start()

			// Start the SSE server
			addr := fmt.Sprintf(":%d", p.Config.Port)
			go func() {
				p.Logger.Info().Str("addr", addr).Msg("Starting SSE server")
				if err := p.SSEServer.Start(addr); err != nil {
					p.Logger.Fatal().Err(err).Msg("SSE server failed")
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			p.Logger.Info().Msg("Shutting down MCP server...")
			p.ConnManager.Stop()
			return p.SSEServer.Shutdown(ctx)
		},
	})
}

// RegisterEventSubscribers registers event handlers with the event bus
func RegisterEventSubscribers(bus events.Bus, cm *manager.ConnectionManager, logger log.Logger) {
	logger.Info().Msg("Registering ConnectionManager event subscribers...")
	bus.Subscribe(events.ServerAdded, cm.HandleServerAdded)
	bus.Subscribe(events.ServerRemoved, cm.HandleServerRemoved)
	bus.Subscribe(events.ToolsProcessedInDB, cm.HandleToolsProcessed)
}
