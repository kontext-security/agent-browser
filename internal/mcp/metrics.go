package mcp

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// Connection metrics
	mcpConnectionsTotal = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "mcp_connections_total",
		Help: "Total number of MCP server connections by state",
	}, []string{"state"})

	// Tool metrics
	mcpToolsTotal = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "mcp_tools_total",
		Help: "Total number of tools by server",
	}, []string{"server_url"})

	mcpToolSyncLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "mcp_tool_sync_latency_seconds",
		Help:    "Latency of tool synchronization operations",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})

	/* // Remove unused metric
	mcpToolSyncErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "mcp_tool_sync_errors_total",
		Help: "Total number of tool synchronization errors",
	}, []string{"operation"})
	*/

	// API metrics - Removed as API client interaction from ConnManager is gone
	/* // Remove unused metric
	mcpAPILatency = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "mcp_api_latency_seconds",
		Help:    "Latency of API operations",
		Buckets: prometheus.DefBuckets,
	}, []string{"operation"})
	*/

	/* // Remove unused metric
	mcpAPIErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "mcp_api_errors_total",
		Help: "Total number of API operation errors",
	}, []string{"operation"})
	*/
)
