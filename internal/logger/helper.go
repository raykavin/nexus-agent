package logger

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/fatih/color"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"golang.org/x/text/cases"
)

// Logger builders

// createJSONLogger creates a JSON-formatted logger
func createJSONLogger(config *Config) (zerolog.Logger, error) {
	output := zerolog.ConsoleWriter{
		Out:           os.Stdout,
		NoColor:       !config.Colored,
		TimeFormat:    config.DateTimeLayout,
		PartsOrder:    []string{"time", "level", "caller", "message"},
		FieldsExclude: []string{"caller"},
	}

	writer, err := resolveLogWriter(config, output)
	if err != nil {
		return zerolog.Logger{}, err
	}

	return log.Output(writer), nil
}

// createConsoleLogger creates a console-formatted logger
func createConsoleLogger(config *Config) (zerolog.Logger, error) {
	output := zerolog.ConsoleWriter{
		Out:        os.Stdout,
		NoColor:    !config.Colored,
		TimeFormat: config.DateTimeLayout,
		PartsOrder: []string{"time", "level", "caller", "message"},
	}

	if config.Colored {
		formatter := &consoleFormatter{config: config}

		output.FormatMessage = formatter.formatMessage
		output.FormatCaller = formatter.formatCaller
		output.FormatLevel = formatter.formatLevel
		output.FormatTimestamp = formatter.formatTimestamp
		output.FormatFieldName = formatter.formatFieldName
		output.FormatFieldValue = formatter.formatFieldValue
		output.FormatErrFieldValue = formatter.formatError
	}

	writer, err := resolveLogWriter(config, output)
	if err != nil {
		return zerolog.Logger{}, err
	}

	return log.Output(writer), nil
}

// Writer resolution

// resolveLogWriter returns the appropriate output writer
func resolveLogWriter(config *Config, stdoutWriter io.Writer) (io.Writer, error) {
	if !config.WriteToFile || config.WritePath == "" {
		return stdoutWriter, nil
	}

	levelWriter, err := createLevelFileWriter(config)
	if err != nil {
		return nil, err
	}

	return zerolog.MultiLevelWriter(stdoutWriter, levelWriter), nil
}

type levelFileWriter struct {
	writers map[zerolog.Level]io.Writer
}

func (w *levelFileWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

func (w *levelFileWriter) WriteLevel(level zerolog.Level, p []byte) (int, error) {
	writer, exists := w.writers[level]
	if !exists {
		return len(p), nil
	}

	if _, err := writer.Write(p); err != nil {
		return 0, err
	}

	return len(p), nil
}

func createLevelFileWriter(config *Config) (zerolog.LevelWriter, error) {
	level, err := zerolog.ParseLevel(config.Level)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(config.WritePath, 0o755); err != nil {
		return nil, err
	}

	writers := make(map[zerolog.Level]io.Writer)
	for _, currentLevel := range getWritableLevels(level) {
		logFilePath := filepath.Join(config.WritePath, fmt.Sprintf("%s.log", currentLevel.String()))
		file, openErr := os.OpenFile(logFilePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
		if openErr != nil {
			return nil, openErr
		}
		writers[currentLevel] = file
	}

	return &levelFileWriter{writers: writers}, nil
}

func getWritableLevels(minLevel zerolog.Level) []zerolog.Level {
	allLevels := []zerolog.Level{
		zerolog.TraceLevel,
		zerolog.DebugLevel,
		zerolog.InfoLevel,
		zerolog.WarnLevel,
		zerolog.ErrorLevel,
		zerolog.FatalLevel,
		zerolog.PanicLevel,
	}

	var levels []zerolog.Level
	for _, level := range allLevels {
		if level >= minLevel {
			levels = append(levels, level)
		}
	}

	return levels
}

// Error helpers

// extractErrorString extracts a string representation from an error-like value
func extractErrorString(i any) string {
	switch v := i.(type) {
	case error:
		return v.Error()
	case string:
		return v
	default:
		return ""
	}
}

// writeErrorTree prints an error structure recursively using tree symbols
func writeErrorTree(
	sb *strings.Builder,
	part string,
	prefix string,
	isLast bool,
	caser cases.Caser,
) {
	errStyle := color.New(color.FgHiRed, color.Bold)
	boldStyle := color.New(color.Bold)

	treeSymbol := treeChar
	nextPrefix := prefix + pipeSpaceChar

	if isLast {
		treeSymbol = lastChar
		nextPrefix = prefix + spaceChar
	}

	part = strings.Trim(part, "\"")

	// Try to match pattern: "Message[details]"
	matches := regexp.
		MustCompile(matchRegex).
		FindStringSubmatch(part)

	if len(matches) == 3 {
		_, _ = fmt.Fprintf(
			sb,
			"\n%s%s %s",
			errStyle.Sprint(prefix),
			errStyle.Sprint(treeSymbol),
			errStyle.Sprint(strings.TrimSpace(matches[1])),
		)

		writeKeyValueTree(sb, matches[2], nextPrefix, caser)
		return
	}

	// Handle format: "Cause:Error"
	if subParts := strings.SplitN(part, errPart, 2); len(subParts) == 2 {
		_, _ = fmt.Fprintf(
			sb,
			"\n%s%s %s",
			errStyle.Sprint(prefix),
			errStyle.Sprint(treeSymbol),
			errStyle.Sprint(strings.TrimSpace(subParts[0])),
		)

		errorDetails := subParts[1]
		detailParts := strings.SplitN(errorDetails, errPart, 2)

		if len(detailParts) == 2 {
			_, _ = fmt.Fprintf(
				sb,
				"\n%s%s %s %s",
				nextPrefix,
				errStyle.Sprint(treeChar),
				boldStyle.Sprint("Causa:"),
				errStyle.Sprint(strings.TrimSpace(detailParts[0])),
			)

			_, _ = fmt.Fprintf(
				sb,
				"\n%s%s %s %s",
				nextPrefix,
				errStyle.Sprint(lastChar),
				boldStyle.Sprint("Erro:"),
				errStyle.Sprint(strings.TrimSpace(detailParts[1])),
			)
		} else {
			_, _ = fmt.Fprintf(
				sb,
				"\n%s%s %s",
				nextPrefix,
				errStyle.Sprint(lastChar),
				errStyle.Sprint(errorDetails),
			)
		}
		return
	}

	// Fallback: print plain message
	_, _ = fmt.Fprintf(
		sb,
		"\n%s%s %s",
		errStyle.Sprint(prefix),
		errStyle.Sprint(treeSymbol),
		errStyle.Sprint(part),
	)
}
