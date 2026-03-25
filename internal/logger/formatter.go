package logger

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fatih/color"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Console formatter

// consoleFormatter handles console output formatting
type consoleFormatter struct {
	config *Config
}

// Level formatting

// formatLevel formats the log level
func (f *consoleFormatter) formatLevel(i any) string {
	levelStr, ok := i.(string)
	if !ok {
		return f.formatUnknownLevel()
	}

	level, exists := logLevels[levelStr]
	if !exists {
		return f.formatUnknownLevel()
	}

	return level.Color.Sprintf(" %s ", level.Text)
}

// formatUnknownLevel formats unknown log levels
func (f *consoleFormatter) formatUnknownLevel() string {
	return color.New(color.FgHiWhite).Sprintf(" UNKN ")
}

// Message formatting

// formatMessage formats the main log message
func (f *consoleFormatter) formatMessage(i any) string {
	msg, ok := i.(string)
	if !ok || len(msg) == 0 {
		return messageColor.Sprint(pipeSpaceChar)
	}

	// Handle multiline messages
	if strings.Contains(msg, "\n") {
		return f.formatMultilineMessage(msg)
	}

	// Truncate or pad single-line messages
	if len(msg) > maxMessageSize {
		msg = msg[:maxMessageSize]
	} else {
		msg = fmt.Sprintf("%-*s", maxMessageSize, msg)
	}

	return messageColor.Sprintf("%s %s", pipeChar, msg)
}

// formatMultilineMessage formats multiline log messages
func (*consoleFormatter) formatMultilineMessage(msg string) string {
	lines := strings.Split(msg, "\n")
	formatted := make([]string, len(lines))

	for i, line := range lines {
		formatted[i] = messageColor.Sprintf("%s %s", pipeChar, line)
	}

	return strings.Join(formatted, "\n")
}

// Caller formatting

// formatCaller formats caller information
func (f *consoleFormatter) formatCaller(i any) string {
	fname, ok := i.(string)
	if !ok || len(fname) == 0 {
		return ""
	}

	caller := filepath.Base(fname)
	parts := strings.Split(caller, callerSplitPart)

	if len(parts) != 2 {
		return callerColor.Sprintf(
			"%s %s %s",
			boxDrawingVLChar,
			caller,
			boxDrawingVRChar,
		)
	}

	file := f.formatFileName(parts[0])
	line := f.formatLineNumber(parts[1])

	return callerColor.Sprintf(
		"%s %s:%s %s",
		boxDrawingVLChar,
		file,
		line,
		boxDrawingVRChar,
	)
}

// formatFileName formats the file name
func (*consoleFormatter) formatFileName(name string) string {
	file := strings.TrimSuffix(name, fileSplitExt)

	if len(file) > maxFileSize {
		return file[:maxFileSize]
	}

	return fmt.Sprintf("%-*s", maxFileSize, file)
}

// formatLineNumber formats the line number
func (*consoleFormatter) formatLineNumber(line string) string {
	if len(line) > maxLineSize {
		return line[len(line)-maxLineSize:]
	}

	return fmt.Sprintf("%0*s", maxLineSize, line)
}

// Timestamp formatting

// formatTimestamp formats log timestamps
func (f *consoleFormatter) formatTimestamp(i any) string {
	strTime, ok := i.(string)
	if !ok {
		return timestampColor.Sprintf(
			"%s %v %s",
			leftSquareBracketChar,
			i,
			rightSquareBracketChar,
		)
	}

	ts, err := time.ParseInLocation(time.RFC3339, strTime, time.Local)
	if err != nil {
		return timestampColor.Sprintf(
			"%s %s %s",
			leftSquareBracketChar,
			strTime,
			rightSquareBracketChar,
		)
	}

	formatted := ts.
		In(time.Local).
		Format(f.config.DateTimeLayout)

	return timestampColor.Sprintf(
		"%s %s %s",
		leftSquareBracketChar,
		formatted,
		rightSquareBracketChar,
	)
}

// Field formatting

// formatFieldName formats structured field names
func (*consoleFormatter) formatFieldName(i any) string {
	name, ok := i.(string)
	if !ok {
		return fmt.Sprintf("%v", i)
	}
	return fieldKeyColor.Sprint(name)
}

// formatFieldValue formats structured field values
func (*consoleFormatter) formatFieldValue(i any) string {
	switch v := i.(type) {
	case string:
		if strings.ContainsAny(v, " \t\n\r\"'") {
			return "=" + fieldValColor.Sprintf("%q", v)
		}
		return "=" + fieldValColor.Sprint(v)

	case int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64:
		return fieldValColor.Sprintf("=%d", v)

	case float32, float64:
		return fieldValColor.Sprintf("=%.2f", v)

	case bool:
		if v {
			return "=" + color.HiGreenString("true")
		}
		return "=" + color.HiRedString("false")

	case nil:
		return "=" + color.HiBlackString("nil")

	default:
		return fieldValColor.Sprintf("=%v", v)
	}
}

// Error formatting

// formatError formats error fields using a tree-like structure
func (*consoleFormatter) formatError(i any) string {
	caser := cases.Title(language.Und)

	errStr := extractErrorString(i)
	if errStr == "" {
		return ""
	}

	var result strings.Builder
	parts := strings.Split(errStr, "]: ")

	for idx, part := range parts {
		part = strings.TrimSpace(part)

		if idx < len(parts)-1 {
			part += "]"
		}

		isLast := idx == len(parts)-1
		writeErrorTree(&result, part, "", isLast, caser)
	}

	return result.String()
}

// writeKeyValueTree prints key=value pairs as tree nodes
func writeKeyValueTree(
	sb *strings.Builder,
	kvStr string,
	prefix string,
	caser cases.Caser,
) {
	errStyle := color.New(color.FgHiRed, color.Bold)
	boldStyle := color.New(color.Bold)

	re := regexp.MustCompile(extractKeyValueRegex)
	matches := re.FindAllStringSubmatch(kvStr, -1)

	for i, match := range matches {
		treeSymbol := treeChar
		if i == len(matches)-1 {
			treeSymbol = lastChar
		}

		key := caser.String(
			strings.ToLower(
				strings.ReplaceAll(
					strings.TrimSpace(match[1]),
					"_",
					" ",
				),
			),
		)

		value := strings.TrimSpace(match[2])
		valueLines := strings.Split(value, "\n")

		for j, line := range valueLines {
			symbol := treeSymbol
			if j > 0 {
				symbol = pipeSpaceChar
			}

			_, _ = fmt.Fprintf(
				sb,
				"\n%s%s %s: %s",
				prefix,
				errStyle.Sprint(symbol),
				boldStyle.Sprint(key),
				errStyle.Sprint(line),
			)
		}
	}
}
