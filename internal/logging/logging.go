// Package logging configures the process-wide slog logger.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/selmant/shelfbridge/internal/config"
)

// Setup installs the default logger. Records always go to stdout; when
// cfg.LogFile is set they are also appended to that file. The returned
// function closes the file and should be called before the process exits.
func Setup(cfg config.Config) (func(), error) {
	return setup(cfg, os.Stdout)
}

func setup(cfg config.Config, stdout io.Writer) (func(), error) {
	out := stdout
	closeFn := func() {}
	if cfg.LogFile != "" {
		f, err := openRotatingFile(cfg.LogFile, cfg.LogFileMaxBytes)
		if err != nil {
			return nil, fmt.Errorf("open LOG_FILE: %w", err)
		}
		out = fanout{stdout, f}
		closeFn = func() { _ = f.Close() }
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: cfg.LogLevel})))
	return closeFn, nil
}

// fanout writes each record to every destination and fails only when all of
// them fail. io.MultiWriter stops at the first error, so a closed stdout (a
// detached process whose console or pipe is gone) would also silence the file.
type fanout []io.Writer

func (f fanout) Write(p []byte) (int, error) {
	var firstErr error
	delivered := false
	for _, w := range f {
		if _, err := w.Write(p); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		delivered = true
	}
	if delivered {
		return len(p), nil
	}
	return 0, firstErr
}

// rotatingFile appends to a file and, once it would grow past max bytes,
// renames it to "<path>.1" (replacing any older one) and starts a new file.
// A max of zero or less disables rotation.
type rotatingFile struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64

	closed bool
}

func openRotatingFile(path string, max int64) (*rotatingFile, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	r := &rotatingFile{path: path, max: max}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotatingFile) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	r.f, r.size = f, info.Size()
	return nil
}

func (r *rotatingFile) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, os.ErrClosed
	}
	if r.f == nil { // the last rotation could not reopen the file
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	if r.max > 0 && r.size > 0 && r.size+int64(len(p)) > r.max {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *rotatingFile) rotate() error {
	if err := r.f.Close(); err != nil {
		return err
	}
	r.f = nil
	// If the rename fails (for example the file is held open by another
	// program), keep appending to the current file instead of losing logs.
	_ = os.Rename(r.path, r.path+".1")
	return r.open()
}

func (r *rotatingFile) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}
