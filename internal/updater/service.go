// Package updater provides the application update service logic.
package updater

import (
	"context"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/client"
)

const defaultPollInterval = 5 * time.Minute // Default interval for polling servers

// Service defines the interface for the updater service.
type Service interface {
	// Start begins the periodic polling process.
	Start(ctx context.Context)
	// Stop gracefully stops the polling process.
	Stop()
	// TriggerPoll forces an immediate poll cycle outside the regular interval.
	TriggerPoll()
}

// service implements the Service interface.
type service struct {
	backendService backend.Service
	mcpClient      client.Client
	bus            events.Bus
	logger         log.Logger
	pollInterval   time.Duration
	stopChan       chan struct{}
	triggerChan    chan struct{}
	shutdownWg     sync.WaitGroup
}

// NewService creates a new updater service.
func NewService(backendService backend.Service, mcpClient client.Client, bus events.Bus, logger log.Logger, pollInterval time.Duration) Service {
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	return &service{
		backendService: backendService,
		mcpClient:      mcpClient,
		bus:            bus,
		logger:         logger,
		pollInterval:   pollInterval,
		stopChan:       make(chan struct{}),
		triggerChan:    make(chan struct{}, 1),
	}
}

// Start begins the polling loop.
func (s *service) Start(ctx context.Context) {
	s.logger.Info().Dur("pollInterval", s.pollInterval).Msg("Starting Updater Service")
	s.shutdownWg.Add(1)
	go s.pollLoop(ctx)

	s.TriggerPoll()
}

// Stop signals the polling loop to terminate and waits for it.
func (s *service) Stop() {
	s.logger.Info().Msg("Stopping Updater Service...")
	close(s.stopChan)
	s.shutdownWg.Wait()
	s.logger.Info().Msg("Updater Service stopped.")
}

// TriggerPoll sends a signal to perform an immediate poll.
func (s *service) TriggerPoll() {
	select {
	case s.triggerChan <- struct{}{}:
		s.logger.Debug().Msg("Poll trigger sent")
	default:
		s.logger.Debug().Msg("Poll trigger skipped, a poll is already pending")
	}
}

// pollLoop is the main goroutine performing periodic checks.
func (s *service) pollLoop(ctx context.Context) {
	defer s.shutdownWg.Done()
	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	s.logger.Info().Msg("Updater poll loop started")
	for {
		select {
		case <-ticker.C:
			s.logger.Debug().Msg("Polling MCP servers due to interval...")
			s.performPollCycle(ctx)
		case <-s.triggerChan:
			s.logger.Debug().Msg("Polling MCP servers due to trigger...")
			s.performPollCycle(ctx)
		case <-s.stopChan:
			s.logger.Info().Msg("Updater poll loop shutting down.")
			return
		case <-ctx.Done():
			s.logger.Info().Err(ctx.Err()).Msg("Updater poll loop shutting down due to context cancellation.")
			return
		}
	}
}

// performPollCycle fetches all servers and attempts to update their tools.
func (s *service) performPollCycle(ctx context.Context) {
	servers, err := s.backendService.ListMCPServers()
	if err != nil {
		s.logger.Error().Err(err).Msg("Error listing servers for polling")
		return
	}

	if len(servers) == 0 {
		s.logger.Debug().Msg("No MCP servers registered, skipping poll cycle.")
		return
	}

	s.logger.Info().Int("count", len(servers)).Msg("Starting poll cycle")
	var wg sync.WaitGroup
	for _, server := range servers {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Context cancelled during poll cycle setup, aborting.")
			return
		case <-s.stopChan:
			s.logger.Info().Msg("Stop signal received during poll cycle setup, aborting.")
			return
		default:
		}

		wg.Add(1)
		go func(srv models.MCPServer) {
			defer wg.Done()
			fetchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()

			s.pollSingleServer(fetchCtx, srv)
		}(server)
	}

	wg.Wait()
	s.logger.Info().Int("count", len(servers)).Msg("Poll cycle finished.")
}

// pollSingleServer handles fetching and processing tools for one server.
func (s *service) pollSingleServer(ctx context.Context, server models.MCPServer) {
	s.logger.Debug().Int64("serverID", server.ID).Str("url", server.URL).Msg("Polling single server")

	fetchedTools, fetchErr := s.mcpClient.FetchTools(server.URL)

	s.backendService.UpdateMCPServerStatus(server.ID, fetchErr)

	if fetchErr != nil {
		s.logger.Warn().Err(fetchErr).Int64("serverID", server.ID).Str("url", server.URL).Msg("Error fetching tools")
		return
	}

	// ProcessFetchedTools now publishes the ToolsUpdatedEvent internally
	_, _, processErr := s.backendService.ProcessFetchedTools(server.ID, fetchedTools)
	if processErr != nil {
		s.logger.Error().Err(processErr).Int64("serverID", server.ID).Str("url", server.URL).Msg("Error processing fetched tools")
		return
	}
	// Success is implicitly handled by the event being published by ProcessFetchedTools
}
