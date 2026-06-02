package logger

import (
	"context"
	"fmt"
	"time"

	"github.com/raykavin/nexus/internal/port"
)

// LoggerAdapter adapts ZerologExtension to the logger interfaces
type LoggerAdapter struct {
	*ZerologExtension
}

// Ensure LoggerAdapter implements required interfaces
var (
	_ port.Logger        = (*LoggerAdapter)(nil)
	_ port.Observability = (*LoggerAdapter)(nil)
)

// Basic logging methods (non-formatted)

// Print logs using Print
func (s *LoggerAdapter) Print(args ...any) {
	s.Logger.Print(args...)
}

// Debug logs at debug level
func (s *LoggerAdapter) Debug(args ...any) {
	s.Logger.Debug().Msg(fmt.Sprint(args...))
}

// Info logs at info level
func (s *LoggerAdapter) Info(args ...any) {
	s.Logger.Info().Msg(fmt.Sprint(args...))
}

// Warn logs at warn level
func (s *LoggerAdapter) Warn(args ...any) {
	s.Logger.Warn().Msg(fmt.Sprint(args...))
}

// Error logs at error level
func (s *LoggerAdapter) Error(args ...any) {
	s.Logger.Error().Msg(fmt.Sprint(args...))
}

// Fatal logs at fatal level
func (s *LoggerAdapter) Fatal(args ...any) {
	s.Logger.Fatal().Msg(fmt.Sprint(args...))
}

// Panic logs at panic level
func (s *LoggerAdapter) Panic(args ...any) {
	s.Logger.Panic().Msg(fmt.Sprint(args...))
}

// Formatted logging methods

// Printf logs using formatted print
func (s *LoggerAdapter) Printf(format string, args ...any) {
	s.Logger.Printf(format, args...)
}

// Debugf logs formatted message at debug level
func (s *LoggerAdapter) Debugf(format string, args ...any) {
	s.Logger.Debug().Msgf(format, args...)
}

// Infof logs formatted message at info level
func (s *LoggerAdapter) Infof(format string, args ...any) {
	s.Logger.Info().Msgf(format, args...)
}

// Warnf logs formatted message at warn level
func (s *LoggerAdapter) Warnf(format string, args ...any) {
	s.Logger.Warn().Msgf(format, args...)
}

// Errorf logs formatted message at error level
func (s *LoggerAdapter) Errorf(format string, args ...any) {
	s.Logger.Error().Msgf(format, args...)
}

// Fatalf logs formatted message at fatal level
func (s *LoggerAdapter) Fatalf(format string, args ...any) {
	s.Logger.Fatal().Msgf(format, args...)
}

// Panicf logs formatted message at panic level
func (s *LoggerAdapter) Panicf(format string, args ...any) {
	s.Logger.Panic().Msgf(format, args...)
}

// Contextual logging

// WithError attaches an error field to the logger
func (s *LoggerAdapter) WithError(err error) port.Logger {
	newLogger := s.With().Err(err).Logger()

	return &LoggerAdapter{
		ZerologExtension: &ZerologExtension{
			Logger: &newLogger,
		},
	}
}

// WithField attaches a single structured field
func (s *LoggerAdapter) WithField(key string, value any) port.Logger {
	newLogger := s.With().Interface(key, value).Logger()

	return &LoggerAdapter{
		ZerologExtension: &ZerologExtension{
			Logger: &newLogger,
		},
	}
}

// WithFields attaches multiple structured fields
func (s *LoggerAdapter) WithFields(fields map[string]any) port.Logger {
	newLogger := s.With().Fields(fields).Logger()

	return &LoggerAdapter{
		ZerologExtension: &ZerologExtension{
			Logger: &newLogger,
		},
	}
}

// Smart logging methods

// Success logs a success message
func (s *LoggerAdapter) Success(msg string) {
	s.ZerologExtension.Success(msg)
}

// Failure logs a failure message
func (s *LoggerAdapter) Failure(msg string) {
	s.ZerologExtension.Failure(msg)
}

// Benchmark logs benchmark execution time
func (s *LoggerAdapter) Benchmark(name string, duration time.Duration) {
	s.ZerologExtension.Benchmark(name, duration)
}

// API logs HTTP request information
func (s *LoggerAdapter) API(
	method string,
	path string,
	remoteAddr string,
	statusCode int,
	duration time.Duration,
) {
	s.ZerologExtension.API(method, path, remoteAddr, statusCode, duration, 4)
}

// WithContext attaches context to observability layer
func (s *LoggerAdapter) WithContext(ctx context.Context) port.Observability {
	s.Logger.WithContext(ctx)

	return &LoggerAdapter{
		ZerologExtension: s.ZerologExtension,
	}
}
