package logger

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyFileWriterRotateAndPrune(t *testing.T) {
	tmp := t.TempDir()
	logPath := filepath.Join(tmp, "logs", "main.log")

	cur := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	w, err := NewDailyFileWriter(logPath, 5)
	if err != nil {
		t.Fatalf("NewDailyFileWriter failed: %v", err)
	}
	w.now = func() time.Time { return cur }
	// Force curDate to match mock clock day 1
	w.curDate = cur.Format(dateLayout)
	defer w.Close()

	// Write across 8 consecutive days (Dec 1 .. Dec 8)
	for day := 0; day < 8; day++ {
		cur = time.Date(2026, 12, 1+day, 12, 0, 0, 0, time.Local)
		if _, err := w.Write([]byte("line-" + cur.Format(dateLayout) + "\n")); err != nil {
			t.Fatalf("write day %d failed: %v", day, err)
		}
	}

	// Active main.log must contain Dec 8 line
	mainData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read main.log failed: %v", err)
	}
	if !strings.Contains(string(mainData), "line-2026-12-08") {
		t.Fatalf("expected active main.log to contain Dec 8, got %q", string(mainData))
	}

	// Archives older than 5 days before Dec 8 (i.e. Dec 1, Dec 2) must be removed;
	// Dec 3..Dec 7 should remain.
	for _, oldDay := range []string{"2026-12-01", "2026-12-02"} {
		if _, err := os.Stat(logPath + "." + oldDay); !os.IsNotExist(err) {
			t.Fatalf("expected archive %s to be pruned", oldDay)
		}
	}
	for _, keepDay := range []string{"2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07"} {
		if _, err := os.Stat(logPath + "." + keepDay); err != nil {
			t.Fatalf("expected archive %s to exist, err=%v", keepDay, err)
		}
	}
}

func TestParseLevelAndFiltering(t *testing.T) {
	cases := []struct {
		raw  string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{"info", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"error", slog.LevelError},
		{"unknown", slog.LevelInfo},
		{"", slog.LevelInfo},
	}
	for _, tc := range cases {
		if got := ParseLevel(tc.raw); got != tc.want {
			t.Fatalf("ParseLevel(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}

	var buf bytes.Buffer
	l := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: ParseLevel("warn")}))
	l.Debug("debug-msg")
	l.Info("info-msg")
	l.Warn("warn-msg")
	l.Error("error-msg")

	out := buf.String()
	if strings.Contains(out, "debug-msg") || strings.Contains(out, "info-msg") {
		t.Fatalf("expected debug/info filtered at warn level, got %q", out)
	}
	if !strings.Contains(out, "warn-msg") || !strings.Contains(out, "error-msg") {
		t.Fatalf("expected warn/error present at warn level, got %q", out)
	}
}
