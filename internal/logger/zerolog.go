package logger

import (
	"fmt"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/pkgerrors"
)

// ZerologExtension adds extra functionality on top of zerolog.Logger
type ZerologExtension struct {
	*zerolog.Logger
	config *Config
}

// New creates a new logger instance
func New(config *Config) (*ZerologExtension, error) {
	if config == nil {
		config = defaultConfig()
	}

	// Configure stack trace marshaler
	zerolog.ErrorStackMarshaler = pkgerrors.MarshalStack

	// Parse and set global log level
	level, err := zerolog.ParseLevel(config.Level)
	if err != nil {
		return nil, fmt.Errorf("invalid logger level: %s", level)
	}

	zerolog.SetGlobalLevel(level)

	// Build logger based on configured format
	logger, err := buildLogger(config)
	if err != nil {
		return nil, err
	}

	// Attach caller information
	logger = logger.With().
		CallerWithSkipFrameCount(3).
		Logger()

	return &ZerologExtension{
		Logger: &logger,
		config: config,
	}, nil
}

// defaultConfig returns the default logger configuration
func defaultConfig() *Config {
	return &Config{
		Level:          "debug",
		DateTimeLayout: time.RFC3339,
		Colored:        true,
		JSONFormat:     false,
		WriteToFile:    false,
	}
}

// buildLogger creates the logger according to the configured format
func buildLogger(config *Config) (zerolog.Logger, error) {
	if config.JSONFormat {
		return createJSONLogger(config)
	}
	return createConsoleLogger(config)
}

// Utility methods

// Success logs a success message
func (zl *ZerologExtension) Success(msg string) {
	zl.Info().Msg(msg)
}

// Failure logs an error message
func (zl *ZerologExtension) Failure(msg string) {
	zl.Error().Msg(msg)
}

// Benchmark logs a benchmark execution result
func (zl *ZerologExtension) Benchmark(name string, duration time.Duration) {
	zl.Debug().
		Str("elapsed", duration.String()).
		Msgf("Benchmark: %s", name)
}

// Specialized logs

// API logs an HTTP API request
func (zl *ZerologExtension) API(
	method, path, remoteAddr string,
	statusCode int,
	duration time.Duration,
	skipFrameCount ...int,
) {
	// Validate required parameters
	if method == "" || path == "" {
		zl.Error().Msg("Invalid API request parameters")
		return
	}

	logger := zl.resolveLoggerWithCaller(skipFrameCount...)

	formattedDuration := duration.
		Round(time.Millisecond).
		String()

	logger.
		WithLevel(zl.getStatusLevel(statusCode)).
		Str("method", method).
		Str("path", path).
		Str("addr", remoteAddr).
		Int("status", statusCode).
		Str("elapsed", formattedDuration).
		Msg("API Request")
}

// WithContext creates a new logger enriched with additional fields
func (zl *ZerologExtension) WithContext(ctx map[string]any) *ZerologExtension {
	builder := zl.With()

	for k, v := range ctx {
		builder = builder.Interface(k, v)
	}

	logger := builder.Logger()

	return &ZerologExtension{
		Logger: &logger,
		config: zl.config,
	}
}

// resolveLoggerWithCaller applies custom caller skip if provided
func (zl *ZerologExtension) resolveLoggerWithCaller(skipFrameCount ...int) *zerolog.Logger {
	if len(skipFrameCount) > 0 && skipFrameCount[0] > 0 {
		newLogger := zl.With().
			CallerWithSkipFrameCount(skipFrameCount[0]).
			Logger()
		return &newLogger
	}
	return zl.Logger
}

// getStatusLevel returns the appropriate log level based on HTTP status code
func (*ZerologExtension) getStatusLevel(statusCode int) zerolog.Level {
	switch {
	case statusCode >= 200 && statusCode < 300:
		return zerolog.InfoLevel
	case statusCode >= 300 && statusCode < 400:
		return zerolog.InfoLevel
	case statusCode >= 400 && statusCode < 500:
		return zerolog.WarnLevel
	case statusCode >= 500:
		return zerolog.ErrorLevel
	default:
		return zerolog.InfoLevel
	}
}
