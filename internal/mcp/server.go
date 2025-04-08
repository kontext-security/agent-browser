// Package mcp implements the MCP server logic.
package mcp

import (
	"context"
	"errors"
	"fmt"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/fx"
)

// Server wraps the MCP server instance
type Server struct {
	mcpServer *server.MCPServer
	sseServer *server.SSEServer
	logger    log.Logger
	addr      string
}

// ServerParams contains the parameters for creating a new Server
type ServerParams struct {
	fx.In
	Logger log.Logger
}

// NewServer creates a new MCP server with configured tools
func NewServer(p ServerParams) *Server {
	// Create MCP server
	mcpServer := server.NewMCPServer(
		"CoBrowser Agent 🚀",
		"1.0.0",
		server.WithToolCapabilities(true),
	)

	// Add hello world tool
	tool := mcp.NewTool("hello_world",
		mcp.WithDescription("Say hello to someone"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the person to greet"),
		),
	)

	// Add tool handler
	mcpServer.AddTool(tool, helloHandler)

	// Create SSE server
	sseServer := server.NewSSEServer(mcpServer)

	return &Server{
		mcpServer: mcpServer,
		sseServer: sseServer,
		logger:    p.Logger,
		addr:      ":8087", // Default to same port as web server
	}
}

// SetAddr sets the address for the server to listen on
func (s *Server) SetAddr(addr string) {
	s.addr = addr
}

// Start starts the MCP server
func (s *Server) Start(lc fx.Lifecycle) error {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Start the server in a goroutine
			go func() {
				s.logger.Info().Str("addr", s.addr).Msg("Starting MCP SSE server")
				if err := s.sseServer.Start(s.addr); err != nil {
					s.logger.Fatal().Err(err).Msg("MCP SSE server Start() failed")
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			s.logger.Info().Msg("Shutting down MCP server...")
			// The SSE server doesn't provide a way to gracefully shutdown yet
			return nil
		},
	})
	return nil
}

func helloHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name, ok := request.Params.Arguments["name"].(string)
	if !ok {
		return nil, errors.New("name must be a string")
	}

	return mcp.NewToolResultText(fmt.Sprintf("Hello, %s!", name)), nil
}
