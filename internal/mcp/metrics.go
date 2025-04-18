package mcp

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics exposed by the MCP package
var (
	// Connection metrics
	MCPConnectionsTotal = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "mcp_connections_total",
		Help: "Total number of MCP server connections by state",
	}, []string{"state"})

	// Tool metrics
	MCPToolsTotal = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "mcp_tools_total",
		Help: "Total number of tools by server",
	}, []string{"server_url"})

	MCPToolSyncLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "mcp_tool_sync_latency_seconds",
		Help:    "Latency of tool synchronization operations",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})
)
