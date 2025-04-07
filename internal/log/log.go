// Package log provides logging utilities and Fx integration.
package log

import (
	"fmt"
	"os"
	"time"

	"github.com/rs/zerolog"
)

// Logger defines a standard logger interface.
// We keep this interface abstract.
type Logger interface {
	Info() *zerolog.Event
	Debug() *zerolog.Event
	Warn() *zerolog.Event
	Error() *zerolog.Event
	Fatal() *zerolog.Event

	// Convenience methods matching standard log, potentially remove later?
	Printf(format string, v ...any)
	Fatalf(format string, v ...any)
	Println(v ...any)
}

// Ensure zerologLogger implements Logger
var _ Logger = (*zerologLogger)(nil)

// zerologLogger wraps zerolog.Logger
type zerologLogger struct {
	logger zerolog.Logger
}

// NewLogger creates a new zerolog-based logger.
// This will be provided to the fx application.
func NewLogger() Logger {
	// TODO: Make level and output configurable (e.g., via config file or env var)
	// Use console writer for development for pretty printing.
	output := zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339}
	zl := zerolog.New(output).Level(zerolog.DebugLevel).With().Timestamp().Logger()

	return &zerologLogger{logger: zl}
}

// --- zerolog.Event based methods ---

func (l *zerologLogger) Info() *zerolog.Event {
	return l.logger.Info()
}

func (l *zerologLogger) Debug() *zerolog.Event {
	return l.logger.Debug()
}

func (l *zerologLogger) Warn() *zerolog.Event {
	return l.logger.Warn()
}

func (l *zerologLogger) Error() *zerolog.Event {
	return l.logger.Error()
}

func (l *zerologLogger) Fatal() *zerolog.Event {
	return l.logger.Fatal()
}

// --- Compatibility methods ---

func (l *zerologLogger) Printf(format string, v ...any) {
	l.logger.Printf(format, v...)
}

func (l *zerologLogger) Fatalf(format string, v ...any) {
	l.logger.Fatal().Msgf(format, v...)
}

func (l *zerologLogger) Println(v ...any) {
	// zerolog doesn't have a direct Println equivalent that takes ...any
	// We can log the string representation or handle specific types.
	// For simplicity, just sending to Debug level for now.
	if len(v) > 0 {
		msg := ""
		for i, item := range v {
			if i > 0 {
				msg += " "
			}
			msg += sprintArg(item) // Helper to format
		}
		l.logger.Debug().Msg(msg)
	} else {
		l.logger.Debug().Msg("")
	}
}

// Simple helper to format args for Println
func sprintArg(arg any) string {
	// Use fmt.Sprint or similar logic
	return fmt.Sprint(arg)
}
