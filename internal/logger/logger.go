package logger

import (
	"github.com/fatih/color"
	"github.com/rs/zerolog"
)

// Formatting constants
const (
	maxMessageSize       = 65
	maxFileSize          = 25
	maxLineSize          = 4
	progressBarLen       = 20
	matchRegex           = `^([^\[]+)\[(.+)\]$`
	extractKeyValueRegex = `(\S+?)=([^\n]+?)(?:, |$)`
	errPart              = ": "
	callerSplitPart      = ":"
	fileSplitExt         = ".go"
)

// Tree drawing symbols
const (
	treeChar               = "├──"
	lastChar               = "└──"
	pipeSpaceChar          = "│   "
	pipeChar               = "│"
	boxDrawingVLChar       = "┤"
	boxDrawingVRChar       = "├"
	leftSquareBracketChar  = "["
	rightSquareBracketChar = "]"
	spaceChar              = "    "
)

// Color scheme
var (
	timestampColor = color.New(color.FgHiCyan, color.Italic)
	callerColor    = color.New(color.FgHiMagenta)
	messageColor   = color.New(color.FgWhite)
	fieldKeyColor  = color.New(color.FgHiYellow)
	fieldValColor  = color.New(color.FgCyan)
)

// Logger configuration

// Config holds logger configuration settings
type Config struct {
	Level          string
	DateTimeLayout string
	Colored        bool
	JSONFormat     bool
	WriteToFile    bool
	WritePath      string
}

// Log level definition

// logLevel represents a log level with its display text and color
type logLevel struct {
	Text  string
	Color *color.Color
}

// logLevels maps zerolog levels to formatted output definitions
var logLevels = map[string]logLevel{
	zerolog.LevelTraceValue: {
		Text:  "TRAC",
		Color: color.New(color.FgHiBlack, color.Bold),
	},
	zerolog.LevelDebugValue: {
		Text:  "DEBG",
		Color: color.New(color.FgHiBlue, color.Bold),
	},
	zerolog.LevelInfoValue: {
		Text:  "INFO",
		Color: color.New(color.FgHiGreen, color.Bold),
	},
	zerolog.LevelWarnValue: {
		Text:  "WARN",
		Color: color.New(color.FgHiYellow, color.Bold),
	},
	zerolog.LevelErrorValue: {
		Text:  "ERRO",
		Color: color.New(color.FgHiRed, color.Bold),
	},
	zerolog.LevelFatalValue: {
		Text:  "FATL",
		Color: color.New(color.FgHiRed, color.Bold),
	},
	zerolog.LevelPanicValue: {
		Text:  "PANC",
		Color: color.New(color.FgWhite, color.BgRed, color.Bold, color.BlinkSlow),
	},
}
