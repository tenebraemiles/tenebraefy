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

func (s slogLogger) logf(level slog.Level, format string, args ...any) {
	if !s.l.Enabled(context.Background(), level) {
		return
	}
	s.l.Log(context.Background(), level, fmt.Sprintf(format, args...))
}

func (s slogLogger) log(level slog.Level, args ...any) {
	if !s.l.Enabled(context.Background(), level) {
		return
	}
	s.l.Log(context.Background(), level, fmt.Sprint(args...))
}

func (s slogLogger) Tracef(format string, args ...any) { s.logf(LevelTrace, format, args...) }
func (s slogLogger) Debugf(format string, args ...any) { s.logf(slog.LevelDebug, format, args...) }
func (s slogLogger) Infof(format string, args ...any)  { s.logf(slog.LevelInfo, format, args...) }
func (s slogLogger) Warnf(format string, args ...any)  { s.logf(slog.LevelWarn, format, args...) }
func (s slogLogger) Errorf(format string, args ...any) { s.logf(slog.LevelError, format, args...) }

func (s slogLogger) Trace(args ...any) { s.log(LevelTrace, args...) }
func (s slogLogger) Debug(args ...any) { s.log(slog.LevelDebug, args...) }
func (s slogLogger) Info(args ...any)  { s.log(slog.LevelInfo, args...) }
func (s slogLogger) Warn(args ...any)  { s.log(slog.LevelWarn, args...) }
func (s slogLogger) Error(args ...any) { s.log(slog.LevelError, args...) }

func (s slogLogger) WithField(key string, value any) librespot.Logger {
	return slogLogger{s.l.With(key, value)}
}

func (s slogLogger) WithError(err error) librespot.Logger {
	return slogLogger{s.l.With("error", err)}
}
