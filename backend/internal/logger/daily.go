package logger

import (
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

const dateLayout = "2006-01-02"

// DailyFileWriter writes logs to a primary file (e.g. logs/main.log) and rotates
// archived files daily as <base>.YYYY-MM-DD, retaining at most keepDays archives.
type DailyFileWriter struct {
	mu       sync.Mutex
	filePath string
	keepDays int
	now      func() time.Time

	curDate string
	file    *os.File
}

// NewDailyFileWriter creates a rotating file writer at filePath.
func NewDailyFileWriter(filePath string, keepDays int) (*DailyFileWriter, error) {
	if keepDays <= 0 {
		keepDays = 5
	}
	w := &DailyFileWriter{
		filePath: filePath,
		keepDays: keepDays,
		now:      time.Now,
	}
	if err := w.openOrRotateLocked(w.now()); err != nil {
		return nil, err
	}
	return w, nil
}

// ParseLevel maps a LOG_LEVEL string (debug|info|warn|error) to slog.Level, defaulting to info.
func ParseLevel(raw string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// Init configures slog (text handler), standard log, and Gin writers to output simultaneously
// to stdout and the daily log file, filtered by LOG_LEVEL.
func Init(logPath string, keepDays int, level string) (io.Closer, error) {
	dw, err := NewDailyFileWriter(logPath, keepDays)
	if err != nil {
		return nil, err
	}
	mw := io.MultiWriter(os.Stdout, dw)
	slogLevel := ParseLevel(level)
	handler := slog.NewTextHandler(mw, &slog.HandlerOptions{Level: slogLevel})
	slog.SetDefault(slog.New(handler))
	log.SetOutput(mw)
	log.SetFlags(log.LstdFlags)
	gin.DefaultWriter = mw
	gin.DefaultErrorWriter = mw
	return dw, nil
}

// GinSlogMiddleware logs HTTP requests through slog with level based on response status.
func GinSlogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		latency := time.Since(start)
		status := c.Writer.Status()

		attrs := []slog.Attr{
			slog.Int("status", status),
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.String("ip", middleware.ClientIP(c)),
			slog.Duration("latency", latency),
		}
		if len(c.Errors) > 0 {
			attrs = append(attrs, slog.String("errors", c.Errors.String()))
		}

		lvl := slog.LevelInfo
		if status >= 500 || len(c.Errors) > 0 {
			lvl = slog.LevelError
		} else if status >= 400 {
			lvl = slog.LevelWarn
		}
		slog.LogAttrs(c.Request.Context(), lvl, "http request", attrs...)
	}
}

func (w *DailyFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	now := w.now()
	today := now.Format(dateLayout)
	if w.file == nil || w.curDate != today {
		if err := w.openOrRotateLocked(now); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

func (w *DailyFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		return err
	}
	return nil
}

func (w *DailyFileWriter) openOrRotateLocked(now time.Time) error {
	dir := filepath.Dir(w.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create log dir: %w", err)
	}

	today := now.Format(dateLayout)
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
		if w.curDate != "" && w.curDate != today {
			_ = os.Rename(w.filePath, w.filePath+"."+w.curDate)
		}
	} else if info, err := os.Stat(w.filePath); err == nil && !info.IsDir() && info.Size() > 0 {
		modDate := info.ModTime().Format(dateLayout)
		if modDate != today {
			_ = os.Rename(w.filePath, w.filePath+"."+modDate)
		}
	}

	f, err := os.OpenFile(w.filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	w.file = f
	w.curDate = today
	w.pruneOldArchivesLocked(now)
	return nil
}

func (w *DailyFileWriter) pruneOldArchivesLocked(now time.Time) {
	dir := filepath.Dir(w.filePath)
	base := filepath.Base(w.filePath)
	prefix := base + "."

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}

	// Keep archives whose date >= today - (keepDays - 1) days (so total days retained <= keepDays including today)
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	cutoff := todayStart.AddDate(0, 0, -w.keepDays)

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		datePart := strings.TrimPrefix(name, prefix)
		t, err := time.ParseInLocation(dateLayout, datePart, now.Location())
		if err != nil {
			continue
		}
		if t.Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}
