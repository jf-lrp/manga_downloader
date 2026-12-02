// Package applog configures structured application logging to a rotating file.
package applog

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// MaxBytes is the maximum size of app.log before it is rotated on Init.
const MaxBytes = 2 << 20

var maxBytes int64 = MaxBytes

// Init ensures dir exists, rotates app.log to app.log.1 if it has reached
// maxBytes, opens app.log for appending, and sets the default slog logger.
func Init(dir string) (io.Closer, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(dir, "app.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() >= maxBytes {
		backupPath := logPath + ".1"
		_ = os.Remove(backupPath)
		_ = os.Rename(logPath, backupPath)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo})))
	return f, nil
}
