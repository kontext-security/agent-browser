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
		l.Logger.Debug().Str("callee", e.FunctionName).Str("caller", e.CallerName).Msg("OnStart hook executing")
	case *fxevent.OnStartExecuted:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Str("callee", e.FunctionName).Str("caller", e.CallerName).Msg("OnStart hook failed")
		} else {
			l.Logger.Debug().Str("callee", e.FunctionName).Str("caller", e.CallerName).Dur("runtime", e.Runtime).Msg("OnStart hook executed")
		}
	case *fxevent.OnStopExecuting:
		l.Logger.Debug().Str("callee", e.FunctionName).Str("caller", e.CallerName).Msg("OnStop hook executing")
	case *fxevent.OnStopExecuted:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Str("callee", e.FunctionName).Str("caller", e.CallerName).Msg("OnStop hook failed")
		} else {
			l.Logger.Debug().Str("callee", e.FunctionName).Str("caller", e.CallerName).Dur("runtime", e.Runtime).Msg("OnStop hook executed")
		}
	case *fxevent.Supplied:
		// Suppress these noisy logs unless debugging Fx directly
		if z, ok := l.Logger.(*zerologLogger); ok && z.logger.GetLevel() <= zerolog.DebugLevel {
			if e.Err != nil {
				l.Logger.Debug().Err(e.Err).Str("type", e.TypeName).Str("module", e.ModuleName).Msg("supplied")
			} else {
				l.Logger.Debug().Str("type", e.TypeName).Str("module", e.ModuleName).Msg("supplied")
			}
		}
	case *fxevent.Provided:
		// Slightly less noisy than Supplied, keep at Debug.
		if e.Err != nil {
			l.Logger.Debug().Err(e.Err).Strs("output_types", e.OutputTypeNames).Str("module", e.ModuleName).Msg("provided")
		} else {
			l.Logger.Debug().Strs("output_types", e.OutputTypeNames).Str("module", e.ModuleName).Msg("provided")

			// Specifically log the logger type when provided, similar to the guide example
			for _, typeName := range e.OutputTypeNames {
				if typeName == "*zap.Logger" || typeName == "log.Logger" || typeName == "*log.zerologLogger" { // Adjust if your type name is different
					l.Logger.Info().Str("type", typeName).Str("constructor", e.ConstructorName).Msg("Logger provided")
				}
			}
		}
	case *fxevent.Replaced:
		// Also noisy, keep at Debug.
		if e.Err != nil {
			l.Logger.Debug().Err(e.Err).Strs("output_types", e.OutputTypeNames).Str("module", e.ModuleName).Msg("replaced")
		} else {
			l.Logger.Debug().Strs("output_types", e.OutputTypeNames).Str("module", e.ModuleName).Msg("replaced")
		}
	case *fxevent.Decorated:
		// Also noisy, keep at Debug.
		if e.Err != nil {
			l.Logger.Debug().Err(e.Err).Strs("output_types", e.OutputTypeNames).Str("module", e.ModuleName).Msg("decorated")
		} else {
			l.Logger.Debug().Strs("output_types", e.OutputTypeNames).Str("decorator", e.DecoratorName).Str("module", e.ModuleName).Msg("decorated")
		}
	case *fxevent.Invoking:
		// Keep Invoking logs at Debug level.
		l.Logger.Debug().Str("function", e.FunctionName).Str("module", e.ModuleName).Msg("invoking")
	case *fxevent.Invoked:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Str("function", e.FunctionName).Str("module", e.ModuleName).Str("trace", e.Trace).Msg("invoke failed")
		} else {
			// Keep successful invokes at Debug level.
			l.Logger.Debug().Str("function", e.FunctionName).Str("module", e.ModuleName).Msg("invoked")
		}
	case *fxevent.Stopping:
		l.Logger.Info().Str("signal", e.Signal.String()).Msg("received signal")
	case *fxevent.Stopped:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Msg("stop failed")
		} else {
			l.Logger.Info().Msg("stopped")
		}
	case *fxevent.RollingBack:
		l.Logger.Error().Err(e.StartErr).Msg("start failed, rolling back")
	case *fxevent.RolledBack:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Msg("rollback failed")
		} else {
			l.Logger.Info().Msg("rolled back")
		}
	case *fxevent.Started:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Msg("start failed")
		} else {
			l.Logger.Info().Msg("started")
		}
	case *fxevent.LoggerInitialized:
		if e.Err != nil {
			l.Logger.Error().Err(e.Err).Msg("custom logger initialization failed")
		} else {
			// Use the provided constructor name if available.
			if e.ConstructorName != "" {
				l.Logger.Info().Str("function", e.ConstructorName).Msg("initialized custom fxevent.Logger")
			} else {
				l.Logger.Info().Msg("initialized custom fxevent.Logger")
			}
		}
	default:
		// Log unexpected event types
		l.Logger.Warn().Str("type", fmt.Sprintf("%T", event)).Msg("received unknown Fx event")
	}
}
