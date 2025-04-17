// Package handlers provides HTTP request handlers.
package handlers

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/templates"
)

// client represents a single connected SSE client.
type client struct {
	id      string             // Unique client ID
	channel chan []byte        // Channel to send messages to the client
	ctx     context.Context    // Client request context
	cancel  context.CancelFunc // Function to cancel the client context
}

// SSEHandler manages Server-Sent Events connections and broadcasts events.
type SSEHandler struct {
	logger     log.Logger
	bus        events.Bus
	bs         backend.Service    // Need backend service to fetch full server details on events
	clients    map[string]*client // Map of connected clients
	mu         sync.RWMutex       // Mutex to protect clients map
	register   chan *client       // Channel for new client registrations
	unregister chan string        // Channel for client deregistrations
	broadcast  chan []byte        // Channel for broadcasting messages to all clients
	ctx        context.Context    // Handler's main context
	cancel     context.CancelFunc // Function to cancel the handler's context
}

// NewSSEHandler creates and starts a new SSEHandler.
func NewSSEHandler(ctx context.Context, logger log.Logger, bus events.Bus, bs backend.Service) *SSEHandler {
	ctx, cancel := context.WithCancel(ctx)
	h := &SSEHandler{
		logger:     logger,
		bus:        bus,
		bs:         bs,
		clients:    make(map[string]*client),
		register:   make(chan *client),
		unregister: make(chan string),
		broadcast:  make(chan []byte, 10), // Buffered channel for broadcasts
		ctx:        ctx,
		cancel:     cancel,
	}
	go h.run()
	// Start event listener in a separate goroutine
	go h.listenToEvents()
	return h
}

// Stop gracefully shuts down the SSEHandler.
func (h *SSEHandler) Stop() {
	h.cancel() // Signal all goroutines to stop
	// Optionally close channels if needed, though context cancellation is preferred
}

// run manages client connections and broadcasts.
func (h *SSEHandler) run() {
	defer func() {
		// Clean up: close all client channels on exit
		h.mu.Lock()
		for _, c := range h.clients {
			close(c.channel)
		}
		h.clients = make(map[string]*client)
		h.mu.Unlock()
		h.logger.Info().Msg("SSE handler run loop stopped.")
	}()

	for {
		select {
		case <-h.ctx.Done():
			return // Handler context cancelled, exit
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client.id] = client
			h.mu.Unlock()
			h.logger.Info().Str("clientID", client.id).Msg("SSE client connected")
			// Send initial state? Could send current server list on connect.
			err := h.sendCurrentServerList(client)
			if err != nil {
				h.logger.Error().Err(err).Str("clientID", client.id).Msg("Failed to send initial server list")
			}

		case clientID := <-h.unregister:
			h.mu.Lock()
			if client, ok := h.clients[clientID]; ok {
				delete(h.clients, clientID)
				close(client.channel) // Close the channel to stop the client's send goroutine
				client.cancel()       // Cancel the client's context
				h.logger.Info().Str("clientID", clientID).Msg("SSE client disconnected")
			}
			h.mu.Unlock()

		case message := <-h.broadcast:
			h.mu.RLock()
			activeClients := make([]*client, 0, len(h.clients))
			for _, c := range h.clients {
				activeClients = append(activeClients, c)
			}
			h.mu.RUnlock()

			// Broadcast to active clients
			for _, client := range activeClients {
				// Non-blocking send to avoid slow clients blocking broadcast
				select {
				case client.channel <- message:
				case <-time.After(100 * time.Millisecond): // Timeout for slow clients
					h.logger.Warn().Str("clientID", client.id).Msg("SSE client send timeout, skipping")
				case <-client.ctx.Done(): // Check if client disconnected during timeout
					h.logger.Debug().Str("clientID", client.id).Msg("SSE client disconnected during broadcast attempt")
				}
			}
		}
	}
}

// ServeHTTP handles incoming HTTP requests for SSE connections.
func (h *SSEHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported!", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// Optional: Set CORS headers if frontend is on a different origin
	// w.Header().Set("Access-Control-Allow-Origin", "*")

	// Create a context for this specific client connection
	clientCtx, clientCancel := context.WithCancel(r.Context())

	// Create a unique ID for the client
	clientID := fmt.Sprintf("client-%d", time.Now().UnixNano())

	client := &client{
		id:      clientID,
		channel: make(chan []byte, 10), // Buffered channel for this client
		ctx:     clientCtx,
		cancel:  clientCancel,
	}

	h.register <- client

	// Ensure client is unregistered when the connection closes or handler stops
	defer func() {
		h.unregister <- client.id
	}()

	// Send initial keep-alive or connection confirmation
	fmt.Fprintf(w, ": connection established\n\n")
	flusher.Flush()

	// Goroutine to listen for messages to send to this client
	go func() {
		for {
			select {
			case <-h.ctx.Done(): // Handler context cancelled
				return
			case <-client.ctx.Done(): // Client context cancelled (disconnect)
				return
			case msg, ok := <-client.channel:
				if !ok {
					return // Channel closed, exit goroutine
				}
				_, err := w.Write(msg) // Use Write directly
				if err != nil {
					h.logger.Error().Err(err).Str("clientID", client.id).Msg("Error writing to SSE client")
					// Consider this an indication to disconnect the client
					client.cancel()
					return
				}
				flusher.Flush() // Flush the data to the client
			}
		}
	}()

	// Keep the connection open by waiting for context cancellation
	<-client.ctx.Done() // Wait for client disconnect or handler stop
	// Defer handles unregistering
}

// listenToEvents subscribes to the event bus and processes events.
func (h *SSEHandler) listenToEvents() {
	// Subscribe to the consolidated ServerDataUpdated event
	h.bus.Subscribe(events.ServerDataUpdated, h.handleServerDataUpdated)
	// Remove individual subscriptions
	// h.bus.Subscribe(events.ServerAdded, h.handleEvent)
	// h.bus.Subscribe(events.ServerRemoved, h.handleEvent)
	// h.bus.Subscribe(events.ServerStatusChanged, h.handleEvent)
	// h.bus.Subscribe(events.ToolsUpdated, h.handleEvent) // Add if needed

	h.logger.Info().Msg("SSE handler subscribed to ServerDataUpdated events")

	// Keep the goroutine alive until the handler context is cancelled
	<-h.ctx.Done()
	h.logger.Info().Msg("SSE event listener stopping due to context cancellation.")
}

// handleServerDataUpdated processes the ServerDataUpdated event and triggers a broadcast.
func (h *SSEHandler) handleServerDataUpdated(event events.Event) {
	// Type assert to check if it's the correct event type (optional but good practice)
	if _, ok := event.(*events.ServerDataUpdatedEvent); !ok {
		h.logger.Warn().Str("eventType", string(event.Type())).Msg("Received unexpected event type in handleServerDataUpdated")
		return
	}

	h.logger.Debug().Str("eventType", string(event.Type())).Msg("SSE handler processing ServerDataUpdated event")
	// Trigger a generic refresh broadcast
	go h.broadcastRefresh()
}

// handleEvent is called by the event bus dispatcher when a subscribed event occurs.
// DEPRECATED: Use handleServerDataUpdated instead.
/*
func (h *SSEHandler) handleEvent(event events.Event) {
	h.logger.Debug().Str("eventType", string(event.Type())).Msg("SSE handler processing event")
	// Process and broadcast in a separate goroutine to avoid blocking the event bus dispatcher
	go h.processAndBroadcastEvent(event)
}
*/

// processAndBroadcastEvent prepares and broadcasts an SSE message for a given event.
// DEPRECATED: Use broadcastRefresh instead.
/*
func (h *SSEHandler) processAndBroadcastEvent(event events.Event) {
	var sseEventName string = "refresh-list" // Use a generic event name
	var serverID int64                       // Declare without initial assignment
	needsBroadcast := false

	// Determine if this event requires a list refresh and get ID if relevant
	switch e := event.(type) {
	case *events.ServerAddedEvent:
		needsBroadcast = true
		serverID = e.Server.ID // Include ID for potential client-side logging
		h.logger.Debug().Int64("serverID", serverID).Msg("SSE trigger: Server added")
	case *events.ServerRemovedEvent:
		needsBroadcast = true
		serverID = e.ServerID
		h.logger.Debug().Int64("serverID", serverID).Msg("SSE trigger: Server removed")
	case *events.ServerStatusChangedEvent:
		needsBroadcast = true
		serverID = e.ServerID
		h.logger.Debug().Int64("serverID", serverID).Str("newState", string(e.NewState)).Msg("SSE trigger: Server status changed")
	// Add other relevant events like ToolsUpdated if they should trigger refresh
	default:
		// Ignore irrelevant events
		// h.logger.Debug().Str("eventType", string(event.Type())).Msg("SSE ignoring irrelevant event")
		return
	}

	if !needsBroadcast {
		return
	}

	// Format and broadcast a simple notification message
	// Including the server ID in the data is optional but can be useful for debugging on the client.
	// For simplicity, we can just send an empty data payload.
	// sseMsg := h.formatSSEMessage(sseEventName, []byte(fmt.Sprintf(`{"serverId": %d}`, serverID)))
	sseMsg := h.formatSSEMessage(sseEventName, nil)
	h.broadcast <- sseMsg
	h.logger.Info().Str("eventName", sseEventName).Msg("Broadcasted SSE message")
}
*/

// broadcastRefresh formats and sends a generic 'refresh-list' SSE message.
func (h *SSEHandler) broadcastRefresh() {
	sseEventName := "refresh-list"
	sseMsg := h.formatSSEMessage(sseEventName, nil) // No data needed for generic refresh
	h.broadcast <- sseMsg
	h.logger.Info().Str("eventName", sseEventName).Msg("Broadcasted SSE refresh message")
}

// formatSSEMessage constructs a message in SSE format.
func (h *SSEHandler) formatSSEMessage(eventName string, data []byte) []byte {
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "event: %s\n", eventName)
	if len(data) > 0 {
		// Handle multi-line data by prefixing each line with "data: "
		// For simple JSON or empty data, this loop might not be strictly necessary
		lines := bytes.Split(data, []byte("\n"))
		for _, line := range lines {
			if len(line) > 0 { // Avoid empty data lines
				fmt.Fprintf(&msg, "data: %s\n", line)
			}
		}
	} else {
		// If data is empty, still need the data line for valid SSE message structure
		fmt.Fprintf(&msg, "data:\n")
	}
	fmt.Fprintf(&msg, "\n") // End of message
	return msg.Bytes()
}

// sendCurrentServerList sends the full, rendered server list body to a specific client.
// Modified to render only the body component.
func (h *SSEHandler) sendCurrentServerList(c *client) error {
	servers, err := h.bs.ListMCPServers()
	if err != nil {
		return fmt.Errorf("failed to list servers for initial SSE send: %w", err)
	}

	// Render the full list BODY component
	component := templates.ServerListBodyComponent(servers) // Renders the <tr> elements
	var buf bytes.Buffer
	err = component.Render(c.ctx, &buf) // Use client context
	if err != nil {
		return fmt.Errorf("failed to render server list body component for SSE: %w", err)
	}

	// Format as SSE message targeting the tbody, use the generic 'refresh-list' event
	// This ensures the initial load also uses the same event mechanism as updates.
	sseMsg := h.formatSSEMessage("refresh-list", buf.Bytes()) // Use refresh-list event name

	// Send non-blockingly to the specific client
	select {
	case c.channel <- sseMsg:
		h.logger.Debug().Str("clientID", c.id).Msg("Sent initial server list body via SSE")
		return nil
	case <-time.After(200 * time.Millisecond):
		return fmt.Errorf("timeout sending initial list to client %s", c.id)
	case <-c.ctx.Done():
		return fmt.Errorf("client %s disconnected before initial list send", c.id)
	}
}
