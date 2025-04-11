// Package config provides functionality for generating and managing
// configuration for agent-browser, including exporting server configuration
// data for consumption by other services.
package config

import (
	"encoding/json"
	"fmt"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/log"
)

// ExportedServer represents the structure of a server entry in the exported config.json.
type ExportedServer struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	// Todo: Add other fields if necessary
}

// ExportedConfig represents the overall structure of the exported config.json.
type ExportedConfig struct {
	Servers []ExportedServer  `json:"servers"`
	Index   map[string]string `json:"index"`
	// ToDo: align with consuming service
}

// Exporter handles the generation of the config.json export.
type Exporter struct {
	backendService backend.Service
	logger         log.Logger
}

// NewExporter creates a new config exporter.
func NewExporter(bs backend.Service, logger log.Logger) *Exporter {
	return &Exporter{
		backendService: bs,
		logger:         logger,
	}
}

// GenerateConfigJSON generates the config.json content based on the current DB state.
func (e *Exporter) GenerateConfigJSON() ([]byte, error) {
	servers, err := e.backendService.ListMCPServers()
	if err != nil {
		e.logger.Error().Err(err).Msg("Error listing servers for config export")
		return nil, fmt.Errorf("failed to list servers for export: %w", err)
	}

	exportedConfig := ExportedConfig{
		Servers: make([]ExportedServer, 0, len(servers)),
		Index:   make(map[string]string),
	}

	for _, srv := range servers {
		exportedServer := ExportedServer{
			Name: srv.Name,
			URL:  srv.URL,
		}
		exportedConfig.Servers = append(exportedConfig.Servers, exportedServer)

		if _, exists := exportedConfig.Index[srv.Name]; exists {
			e.logger.Warn().Str("name", srv.Name).Msg("Duplicate server name found during config export. Index may be ambiguous.")
		}
		exportedConfig.Index[srv.Name] = srv.URL
	}

	jsonData, err := json.MarshalIndent(exportedConfig, "", "  ")
	if err != nil {
		e.logger.Error().Err(err).Msg("Error marshaling config export data")
		return nil, fmt.Errorf("failed to marshal config data: %w", err)
	}

	return jsonData, nil
}

// TODO: Decide how and when GenerateConfigJSON is called.
// - Triggered after DB changes?
// - Via an API endpoint (e.g., GET /api/config/export)?
// - Written to a file periodically or on change? Who consumes this file at all?
