package shellenv

import (
	"log/slog"
	"sync/atomic"
)

// logger is where the package says what it did, and what failed, along the
// way. It discards it until SetLogger is called: the command-line program
// leaves the default logger on its standard error, where what is logged
// here, errors that can quote text from outside among it, would reach the
// terminal as it is.
var logger atomic.Pointer[slog.Logger]

func init() { SetLogger(nil) }

// SetLogger routes what the package logs to l, such as the log file of the
// app, and discards it again with nil.
func SetLogger(l *slog.Logger) {
	if l == nil {
		l = slog.New(slog.DiscardHandler)
	}
	logger.Store(l)
}

// logs is the logger the package logs to.
func logs() *slog.Logger { return logger.Load() }
