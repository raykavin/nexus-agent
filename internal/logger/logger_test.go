package logger

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestDefaultConfig(t *testing.T) {
	cfg := defaultConfig()
	if cfg == nil {
		t.Fatal("expected default config")
	}
	if cfg.Level != "debug" || cfg.DateTimeLayout == "" {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
}

func TestNewWithInvalidLevel(t *testing.T) {
	_, err := New(&Config{Level: "not-a-level"})
	if err == nil {
		t.Fatal("expected error for invalid level")
	}
}

func TestBuildLoggerConsoleAndJSON(t *testing.T) {
	cfgConsole := &Config{Level: "info", DateTimeLayout: time.RFC3339, Colored: false, JSONFormat: false}
	if _, err := buildLogger(cfgConsole); err != nil {
		t.Fatalf("build console logger: %v", err)
	}

	cfgJSON := &Config{Level: "info", DateTimeLayout: time.RFC3339, Colored: false, JSONFormat: true}
	if _, err := buildLogger(cfgJSON); err != nil {
		t.Fatalf("build json logger: %v", err)
	}
}

func TestGetWritableLevels(t *testing.T) {
	levels := getWritableLevels(zerolog.WarnLevel)
	if len(levels) == 0 {
		t.Fatal("expected levels for warn minimum")
	}
	if levels[0] != zerolog.WarnLevel {
		t.Fatalf("unexpected first writable level: %v", levels[0])
	}
	if levels[len(levels)-1] != zerolog.PanicLevel {
		t.Fatalf("unexpected last writable level: %v", levels[len(levels)-1])
	}
}

func TestExtractErrorString(t *testing.T) {
	err := errors.New("boom")
	if got := extractErrorString(err); got != "boom" {
		t.Fatalf("unexpected error string: %q", got)
	}
	if got := extractErrorString("plain"); got != "plain" {
		t.Fatalf("unexpected string extraction: %q", got)
	}
	if got := extractErrorString(123); got != "" {
		t.Fatalf("expected empty extraction for unsupported type, got %q", got)
	}
}

func TestResolveLogWriterWithoutFile(t *testing.T) {
	w, err := resolveLogWriter(&Config{WriteToFile: false}, &strings.Builder{})
	if err != nil {
		t.Fatalf("resolve log writer: %v", err)
	}
	if w == nil {
		t.Fatal("expected stdout writer")
	}
}

func TestCreateLevelFileWriterAndWrite(t *testing.T) {
	tmp := t.TempDir()
	cfg := &Config{Level: "info", WritePath: tmp}

	levelWriter, err := createLevelFileWriter(cfg)
	if err != nil {
		t.Fatalf("create level file writer: %v", err)
	}

	payload := []byte("log-line\n")
	if _, err := levelWriter.WriteLevel(zerolog.InfoLevel, payload); err != nil {
		t.Fatalf("write info level: %v", err)
	}
	if _, err := levelWriter.WriteLevel(zerolog.DebugLevel, payload); err != nil {
		t.Fatalf("write debug level: %v", err)
	}

	infoPath := filepath.Join(tmp, "info.log")
	data, err := os.ReadFile(infoPath)
	if err != nil {
		t.Fatalf("read info log file: %v", err)
	}
	if !strings.Contains(string(data), "log-line") {
		t.Fatalf("unexpected info log content: %q", string(data))
	}

	debugPath := filepath.Join(tmp, "debug.log")
	if _, err := os.Stat(debugPath); err == nil {
		t.Fatalf("did not expect debug log file when minimum level is info")
	}
}

func TestLevelFileWriterWriteLevelMissingLevel(t *testing.T) {
	lw := &levelFileWriter{writers: map[zerolog.Level]io.Writer{}}
	if _, err := lw.WriteLevel(zerolog.InfoLevel, []byte("x")); err != nil {
		t.Fatalf("missing level should be ignored, got error: %v", err)
	}
}

func TestZerologExtensionHelpers(t *testing.T) {
	zl, err := New(&Config{Level: "debug", DateTimeLayout: time.RFC3339, Colored: false, JSONFormat: false})
	if err != nil {
		t.Fatalf("new logger: %v", err)
	}

	if zl.getStatusLevel(200) != zerolog.InfoLevel {
		t.Fatal("expected info level for 2xx")
	}
	if zl.getStatusLevel(404) != zerolog.WarnLevel {
		t.Fatal("expected warn level for 4xx")
	}
	if zl.getStatusLevel(500) != zerolog.ErrorLevel {
		t.Fatal("expected error level for 5xx")
	}

	ctxLogger := zl.WithContext(map[string]any{"request_id": "abc"})
	if ctxLogger == nil || ctxLogger.Logger == nil {
		t.Fatal("expected logger with context")
	}

	zl.Success("ok")
	zl.Failure("fail")
	zl.Benchmark("bench", 10*time.Millisecond)
	zl.API("GET", "/health", "127.0.0.1", 200, 5*time.Millisecond)
	zl.API("", "", "", 0, 0)
}

func TestCreateLevelFileWriterInvalidLevel(t *testing.T) {
	_, err := createLevelFileWriter(&Config{Level: "invalid", WritePath: t.TempDir()})
	if err == nil {
		t.Fatal("expected error for invalid level")
	}
}
