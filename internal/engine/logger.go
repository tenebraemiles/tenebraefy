package engine

import (
	"context"
	"fmt"
	"log/slog"

	librespot "github.com/devgianlu/go-librespot"
)

// LevelTrace is below slog.LevelDebug; go-librespot logs every packet at it.
const LevelTrace = slog.LevelDebug - 4

// slogLogger adapts a *slog.Logger to librespot.Logger.
type slogLogger struct {
	l *slog.Logger
}

func newLogger(l *slog.Logger) librespot.Logger {
	return slogLogger{l}
}

func (s slogLogger) log(level slog.Level, msg string) {
	s.l.Log(context.Background(), level, msg)
}

func (s slogLogger) Tracef(format string, args ...any) {
	s.log(LevelTrace, fmt.Sprintf(format, args...))
}
func (s slogLogger) Debugf(format string, args ...any) {
	s.log(slog.LevelDebug, fmt.Sprintf(format, args...))
}
func (s slogLogger) Infof(format string, args ...any) {
	s.log(slog.LevelInfo, fmt.Sprintf(format, args...))
}
func (s slogLogger) Warnf(format string, args ...any) {
	s.log(slog.LevelWarn, fmt.Sprintf(format, args...))
}
func (s slogLogger) Errorf(format string, args ...any) {
	s.log(slog.LevelError, fmt.Sprintf(format, args...))
}

func (s slogLogger) Trace(args ...any) { s.log(LevelTrace, fmt.Sprint(args...)) }
func (s slogLogger) Debug(args ...any) { s.log(slog.LevelDebug, fmt.Sprint(args...)) }
func (s slogLogger) Info(args ...any)  { s.log(slog.LevelInfo, fmt.Sprint(args...)) }
func (s slogLogger) Warn(args ...any)  { s.log(slog.LevelWarn, fmt.Sprint(args...)) }
func (s slogLogger) Error(args ...any) { s.log(slog.LevelError, fmt.Sprint(args...)) }

func (s slogLogger) WithField(key string, value any) librespot.Logger {
	return slogLogger{s.l.With(key, value)}
}

func (s slogLogger) WithError(err error) librespot.Logger {
	return slogLogger{s.l.With("error", err)}
}
