// Package events provides an event bus implementation for internal application events.
// It supports publishing events and subscribing to specific event types.
package events

import (
	"sync"

	"github.com/rs/zerolog/log"
)

// HandlerFunc defines the function signature for event handlers.
type HandlerFunc func(event Event)

// Bus provides a simple publish/subscribe mechanism for internal events.
type Bus interface {
	Publish(event Event)
	Subscribe(eventType EventType, handler HandlerFunc)
	// TODO: Add Unsubscribe if needed later
}

// simpleBus implements the Bus interface.
type simpleBus struct {
	mu       sync.RWMutex
	handlers map[EventType][]HandlerFunc
}

// NewBus creates a new simple event bus.
func NewBus() Bus {
	return &simpleBus{
		handlers: make(map[EventType][]HandlerFunc),
	}
}

// Publish sends an event to all registered handlers for its type.
func (b *simpleBus) Publish(event Event) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if handlers, ok := b.handlers[event.Type()]; ok {
		log.Debug().Str("eventType", string(event.Type())).Int("handlerCount", len(handlers)).Msg("Publishing event")
		// Execute handlers concurrently for potentially better performance,
		// but be aware handlers must be thread-safe if they modify shared state.
		// Or execute sequentially if order matters or handlers are not thread-safe.
		for _, handler := range handlers {
			// Run handler in a goroutine to avoid blocking the publisher
			go func(h HandlerFunc, ev Event) {
				// Optional: Add panic recovery within the goroutine
				defer func() {
					if r := recover(); r != nil {
						log.Error().Interface("panicValue", r).Str("eventType", string(ev.Type())).Msg("Panic recovered in event handler")
					}
				}()
				h(ev)
			}(handler, event)
		}
	} else {
		log.Debug().Str("eventType", string(event.Type())).Msg("No handlers registered for event type")
	}
}

// Subscribe registers a handler function for a specific event type.
func (b *simpleBus) Subscribe(eventType EventType, handler HandlerFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.handlers[eventType] = append(b.handlers[eventType], handler)
	log.Info().Str("eventType", string(eventType)).Msg("Registered new event handler")
}
