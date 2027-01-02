// Package logtest writes logs for tests to search.
package logtest

import (
	"io"
	"log/slog"
)

// Handler writes a text log without each line's time. Use it in a test that searches the log for a number,
// such as "37.9" or "503": the time can hold the same digits.
func Handler(w io.Writer) slog.Handler {
	return slog.NewTextHandler(w, &slog.HandlerOptions{ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
		// A logged field named "time" that holds text is not the line's time, so it stays.
		if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
			return slog.Attr{}
		}
		return a
	}})
}
