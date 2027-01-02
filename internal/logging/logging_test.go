package logging

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/selmant/shelfbridge/internal/config"
)

func restoreDefault(t *testing.T) {
	t.Helper()
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })
}

func TestSetupWritesToStdoutAndFile(t *testing.T) {
	restoreDefault(t)
	path := filepath.Join(t.TempDir(), "logs", "shelfbridge.log")
	var stdout bytes.Buffer

	closeFn, err := setup(config.Config{LogFile: path, LogLevel: slog.LevelInfo}, &stdout)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	slog.Info("hello", "n", 1)
	slog.Debug("hidden")
	closeFn()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	for name, got := range map[string]string{"file": string(data), "stdout": stdout.String()} {
		if !strings.Contains(got, "msg=hello") || !strings.Contains(got, "n=1") {
			t.Errorf("%s missing info record: %q", name, got)
		}
		if strings.Contains(got, "hidden") {
			t.Errorf("%s has a debug record at info level: %q", name, got)
		}
	}
}

func TestSetupDebugLevel(t *testing.T) {
	restoreDefault(t)
	var stdout bytes.Buffer
	closeFn, err := setup(config.Config{LogLevel: slog.LevelDebug}, &stdout)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	defer closeFn()
	slog.Debug("shown")
	if !strings.Contains(stdout.String(), "msg=shown") {
		t.Fatalf("debug record missing: %q", stdout.String())
	}
}

func TestSetupAppendsToExistingFile(t *testing.T) {
	restoreDefault(t)
	path := filepath.Join(t.TempDir(), "shelfbridge.log")
	if err := os.WriteFile(path, []byte("earlier run\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	closeFn, err := setup(config.Config{LogFile: path}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	slog.Info("second run")
	closeFn()

	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "earlier run\n") || !strings.Contains(string(data), "second run") {
		t.Fatalf("file was not appended to: %q", data)
	}
}

func TestSetupFailsOnUnusableFile(t *testing.T) {
	restoreDefault(t)
	// A directory cannot be opened as a log file.
	if _, err := setup(config.Config{LogFile: t.TempDir()}, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRotatingFileRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shelfbridge.log")
	f, err := openRotatingFile(path, 20)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for _, line := range []string{"first line 0123\n", "second line 012\n", "third line 0123\n"} {
		if _, err := f.Write([]byte(line)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	current, _ := os.ReadFile(path)
	previous, _ := os.ReadFile(path + ".1")
	if string(current) != "third line 0123\n" {
		t.Errorf("current = %q", current)
	}
	if string(previous) != "second line 012\n" {
		t.Errorf("previous = %q", previous)
	}
}

func TestRotatingFileNoLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shelfbridge.log")
	f, err := openRotatingFile(path, 0)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	for i := 0; i < 3; i++ {
		_, _ = f.Write([]byte("0123456789\n"))
	}
	_ = f.Close()
	if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
		t.Fatalf("unexpected rotation, stat err = %v", err)
	}
	if info, _ := os.Stat(path); info.Size() != 33 {
		t.Fatalf("size = %d", info.Size())
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("stdout is gone") }

func TestFileStillWrittenWhenStdoutFails(t *testing.T) {
	restoreDefault(t)
	path := filepath.Join(t.TempDir(), "shelfbridge.log")
	closeFn, err := setup(config.Config{LogFile: path}, brokenWriter{})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	slog.Info("still here")
	closeFn()

	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "still here") {
		t.Fatalf("record lost when stdout failed: %q", data)
	}
}

func TestRotatingFileRecoversFromFailedReopen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	r, err := openRotatingFile(filepath.Join(dir, "a.log"), 8)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = r.Write([]byte("first---"))
	if err := os.Rename(dir, dir+".away"); err != nil {
		t.Skip("open files cannot be moved here:", err)
	}
	if _, err := r.Write([]byte("lost")); err == nil {
		t.Fatal("expected the reopen to fail")
	}
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Write([]byte("back")); err != nil {
		t.Fatalf("log file not reopened: %v", err)
	}
}
