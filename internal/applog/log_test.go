package applog

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func restoreDefaultLogger(t *testing.T) {
	t.Helper()
	prev := slog.Default()
	t.Cleanup(func() {
		slog.SetDefault(prev)
	})
}

func TestInitCreatesLogFileAndLogsInfo(t *testing.T) {
	restoreDefaultLogger(t)

	dir := filepath.Join(t.TempDir(), "nested", "logs")
	closer, err := Init(dir)
	if err != nil {
		t.Fatalf("Init(%q) error = %v", dir, err)
	}

	slog.Debug("debug should not appear")
	slog.Info("startup complete", "port", 8080)

	if err := closer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatalf("ReadFile(app.log) error = %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "startup complete") || !strings.Contains(content, "port=8080") {
		t.Fatalf("app.log missing expected info log; got:\n%s", content)
	}
	if strings.Contains(content, "debug should not appear") {
		t.Fatalf("app.log unexpectedly recorded debug log; got:\n%s", content)
	}
}

func TestInitRotatesAtLimit(t *testing.T) {
	restoreDefaultLogger(t)

	prevLimit := maxBytes
	maxBytes = 32
	t.Cleanup(func() {
		maxBytes = prevLimit
	})

	dir := t.TempDir()
	logPath := filepath.Join(dir, "app.log")
	backupPath := filepath.Join(dir, "app.log.1")

	c1, err := Init(dir)
	if err != nil {
		t.Fatalf("first Init error = %v", err)
	}
	slog.Info("first generation message exceeding limit")
	if err := c1.Close(); err != nil {
		t.Fatalf("first Close error = %v", err)
	}

	c2, err := Init(dir)
	if err != nil {
		t.Fatalf("second Init error = %v", err)
	}
	slog.Info("second generation message exceeding limit")
	if err := c2.Close(); err != nil {
		t.Fatalf("second Close error = %v", err)
	}

	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("ReadFile(app.log.1) error = %v", err)
	}
	if !strings.Contains(string(backupData), "first generation") {
		t.Fatalf("app.log.1 missing first generation log; got:\n%s", string(backupData))
	}

	curData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(app.log) error = %v", err)
	}
	if !strings.Contains(string(curData), "second generation") || strings.Contains(string(curData), "first generation") {
		t.Fatalf("app.log unexpected contents after first rotation; got:\n%s", string(curData))
	}

	// Third Init should replace existing app.log.1 with the second generation log.
	c3, err := Init(dir)
	if err != nil {
		t.Fatalf("third Init error = %v", err)
	}
	slog.Info("third generation")
	if err := c3.Close(); err != nil {
		t.Fatalf("third Close error = %v", err)
	}

	backupData2, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("ReadFile(app.log.1) after second rotation error = %v", err)
	}
	if !strings.Contains(string(backupData2), "second generation") || strings.Contains(string(backupData2), "first generation") {
		t.Fatalf("app.log.1 not replaced on second rotation; got:\n%s", string(backupData2))
	}

	curData2, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("ReadFile(app.log) after second rotation error = %v", err)
	}
	if !strings.Contains(string(curData2), "third generation") {
		t.Fatalf("app.log missing third generation log; got:\n%s", string(curData2))
	}
}
