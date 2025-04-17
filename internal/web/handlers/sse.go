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
	bs         backend.Service    // Backend service to fetch server details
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
	go h.listenToEvents()
	return h
}

// Stop gracefully shuts down the SSEHandler.
func (h *SSEHandler) Stop() {
	h.cancel()
}

// run manages client connections and broadcasts.
func (h *SSEHandler) run() {
	defer func() {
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
			return
		case client := <-h.register:
			h.mu.Lock()
			h.clients[client.id] = client
			h.mu.Unlock()
			h.logger.Info().Str("clientID", client.id).Msg("SSE client connected")

			err := h.sendCurrentServerList(client)
			if err != nil {
				h.logger.Error().Err(err).Str("clientID", client.id).Msg("Failed to send initial server list")
			}

		case clientID := <-h.unregister:
			h.mu.Lock()
			if client, ok := h.clients[clientID]; ok {
				delete(h.clients, clientID)
				close(client.channel)
				client.cancel()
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

			for _, client := range activeClients {
				select {
				case client.channel <- message:
				case <-time.After(100 * time.Millisecond):
					h.logger.Warn().Str("clientID", client.id).Msg("SSE client send timeout, skipping")
				case <-client.ctx.Done():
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

	clientCtx, clientCancel := context.WithCancel(r.Context())
	clientID := fmt.Sprintf("client-%d", time.Now().UnixNano())

	client := &client{
		id:      clientID,
		channel: make(chan []byte, 10),
		ctx:     clientCtx,
		cancel:  clientCancel,
	}

	h.register <- client

	defer func() {
		h.unregister <- client.id
	}()

	fmt.Fprintf(w, ": connection established\n\n")
	flusher.Flush()

	go func() {
		for {
			select {
			case <-h.ctx.Done():
				return
			case <-client.ctx.Done():
				return
			case msg, ok := <-client.channel:
				if !ok {
					return
				}
				_, err := w.Write(msg)
				if err != nil {
					h.logger.Error().Err(err).Str("clientID", client.id).Msg("Error writing to SSE client")
					client.cancel()
					return
				}
				flusher.Flush()
			}
		}
	}()

	<-client.ctx.Done()
}

// listenToEvents subscribes to the event bus and processes events.
func (h *SSEHandler) listenToEvents() {
	h.bus.Subscribe(events.ServerDataUpdated, h.handleServerDataUpdated)
	h.logger.Info().Msg("SSE handler subscribed to ServerDataUpdated events")

	<-h.ctx.Done()
	h.logger.Info().Msg("SSE event listener stopping due to context cancellation.")
}

// handleServerDataUpdated processes the ServerDataUpdated event and triggers a broadcast.
func (h *SSEHandler) handleServerDataUpdated(event events.Event) {
	if _, ok := event.(*events.ServerDataUpdatedEvent); !ok {
		h.logger.Warn().Str("eventType", string(event.Type())).Msg("Received unexpected event type in handleServerDataUpdated")
		return
	}

	h.logger.Debug().Str("eventType", string(event.Type())).Msg("SSE handler processing ServerDataUpdated event")
	go h.broadcastRefresh()
}

// broadcastRefresh formats and sends a generic 'refresh-list' SSE message.
func (h *SSEHandler) broadcastRefresh() {
	sseEventName := "refresh-list"
	sseMsg := h.formatSSEMessage(sseEventName, nil)
	h.broadcast <- sseMsg
	h.logger.Info().Str("eventName", sseEventName).Msg("Broadcasted SSE refresh message")
}

// formatSSEMessage constructs a message in SSE format.
func (h *SSEHandler) formatSSEMessage(eventName string, data []byte) []byte {
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "event: %s\n", eventName)
	if len(data) > 0 {
		lines := bytes.Split(data, []byte("\n"))
		for _, line := range lines {
			if len(line) > 0 {
				fmt.Fprintf(&msg, "data: %s\n", line)
			}
		}
	} else {
		fmt.Fprintf(&msg, "data:\n")
	}
	fmt.Fprintf(&msg, "\n")
	return msg.Bytes()
}

// sendCurrentServerList sends the full, rendered server list body to a specific client.
func (h *SSEHandler) sendCurrentServerList(c *client) error {
	servers, err := h.bs.ListMCPServers()
	if err != nil {
		return fmt.Errorf("failed to list servers for initial SSE send: %w", err)
	}

	component := templates.ServerListBodyComponent(servers)
	var buf bytes.Buffer
	err = component.Render(c.ctx, &buf)
	if err != nil {
		return fmt.Errorf("failed to render server list body component for SSE: %w", err)
	}

	sseMsg := h.formatSSEMessage("refresh-list", buf.Bytes())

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
