// Package log provides an adapter for Fx logging using zerolog.
package log

import (
	"fmt"

	"github.com/rs/zerolog"
	"go.uber.org/fx/fxevent"
)

// FxZerologAdapter implements fxevent.Logger, sending Fx logs to a zerolog.Logger.
type FxZerologAdapter struct {
	Logger Logger // Use your abstract Logger interface (defined in log.go in the same package)
}

// Ensure FxZerologAdapter implements fxevent.Logger
var _ fxevent.Logger = (*FxZerologAdapter)(nil)

// NewFxZerologAdapter creates a new adapter.
func NewFxZerologAdapter(logger Logger) *FxZerologAdapter {
	return &FxZerologAdapter{Logger: logger}
}

// LogEvent logs the given event to the underlying zerolog logger.
// It maps Fx event types to appropriate log levels and messages.
func (l *FxZerologAdapter) LogEvent(event fxevent.Event) {
	switch e := event.(type) {
	case *fxevent.OnStartExecuting:
		// Only log start hooks at debug level when they have a caller name
		if e.CallerName != "" {
			l.Logger.Debug().
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Msg("OnStart hook executing")
		}
	case *fxevent.OnStartExecuted:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Msg("OnStart hook failed")
		} else if e.CallerName != "" {
			// Only log successful executions with caller info
			l.Logger.Debug().
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Dur("runtime", e.Runtime).
				Msg("OnStart hook executed")
		}
	case *fxevent.OnStopExecuting:
		// Only log stop hooks at debug level when they have a caller name
		if e.CallerName != "" {
			l.Logger.Debug().
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Msg("OnStop hook executing")
		}
	case *fxevent.OnStopExecuted:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Msg("OnStop hook failed")
		} else if e.CallerName != "" {
			// Only log successful executions with caller info
			l.Logger.Debug().
				Str("callee", e.FunctionName).
				Str("caller", e.CallerName).
				Dur("runtime", e.Runtime).
				Msg("OnStop hook executed")
		}
	case *fxevent.Supplied:
		// Suppress these noisy logs completely - they're not useful in production
		// and can be enabled by setting log level to trace if needed
		return
	case *fxevent.Provided:
		// Only log at trace level (effectively suppressed)
		if z, ok := l.Logger.(*zerologLogger); ok && z.logger.GetLevel() <= zerolog.TraceLevel {
			if e.Err != nil {
				l.Logger.Debug().
					Err(e.Err).
					Strs("output_types", e.OutputTypeNames).
					Str("module", e.ModuleName).
					Msg("provided")
			} else {
				l.Logger.Debug().
					Strs("output_types", e.OutputTypeNames).
					Str("module", e.ModuleName).
					Msg("provided")
			}

			// Special case for our logger
			for _, typeName := range e.OutputTypeNames {
				if typeName == "log.Logger" {
					l.Logger.Info().
						Str("type", typeName).
						Str("constructor", e.ConstructorName).
						Msg("Logger provided")
				}
			}
		}
	case *fxevent.Replaced:
		// Suppress these noisy logs
		return
	case *fxevent.Decorated:
		// Suppress these noisy logs
		return
	case *fxevent.Invoking:
		// Only log at debug level for non-empty modules
		if e.ModuleName != "" {
			l.Logger.Debug().
				Str("function", e.FunctionName).
				Str("module", e.ModuleName).
				Msg("invoking")
		}
	case *fxevent.Invoked:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Str("function", e.FunctionName).
				Str("module", e.ModuleName).
				Str("trace", e.Trace).
				Msg("invoke failed")
		} else if e.ModuleName != "" {
			// Only log successful invokes at debug level for non-empty modules
			l.Logger.Debug().
				Str("function", e.FunctionName).
				Str("module", e.ModuleName).
				Msg("invoked")
		}
	case *fxevent.Stopping:
		l.Logger.Info().
			Str("signal", e.Signal.String()).
			Msg("received signal")
	case *fxevent.Stopped:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Msg("stop failed")
		} else {
			l.Logger.Info().Msg("stopped")
		}
	case *fxevent.RollingBack:
		l.Logger.Error().
			Err(e.StartErr).
			Msg("start failed, rolling back")
	case *fxevent.RolledBack:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Msg("rollback failed")
		} else {
			l.Logger.Info().Msg("rolled back")
		}
	case *fxevent.Started:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Msg("start failed")
		} else {
			l.Logger.Info().Msg("started")
		}
	case *fxevent.LoggerInitialized:
		if e.Err != nil {
			l.Logger.Error().
				Err(e.Err).
				Msg("custom logger initialization failed")
		} else {
			// Use the provided constructor name if available.
			if e.ConstructorName != "" {
				l.Logger.Info().
					Str("function", e.ConstructorName).
					Msg("initialized custom fxevent.Logger")
			} else {
				l.Logger.Info().Msg("initialized custom fxevent.Logger")
			}
		}
	default:
		// Don't log unknown event types at warning level - it's just noise
		l.Logger.Debug().
			Str("type", fmt.Sprintf("%T", event)).
			Msg("received unknown Fx event")
	}
}
