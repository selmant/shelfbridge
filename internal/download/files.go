package download

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	stallTimeout  = time.Minute
	fileRetention = 24 * time.Hour
	doneSuffix    = ".book"
	partSuffix    = ".part"
)

// errStillFetching means the file is not complete yet; the transfer goes on.
var errStillFetching = errors.New("still fetching the file from the source, try again later")

// fileCache keeps fetched files on disk. Each transfer runs in the
// background, so it outlives the request that started it, and a later request
// for the same file joins it or finds it finished.
type fileCache struct {
	dir       string
	client    *http.Client
	maxBytes  int64
	timeout   time.Duration // one whole transfer
	stall     time.Duration // time without any data
	retention time.Duration

	mu   sync.Mutex
	jobs map[string]*fileJob
}

type fileJob struct {
	done chan struct{}
	err  error // set before done is closed
}

// get returns the path of the complete file for key, starting a transfer if
// needed and waiting for it at most wait. resolve gives the upstream URL.
func (c *fileCache) get(ctx context.Context, key string, wait time.Duration, resolve func(context.Context) (string, error)) (string, error) {
	sum := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(sum[:])
	path := filepath.Join(c.dir, name+doneSuffix)

	c.mu.Lock()
	job := c.jobs[name]
	if job == nil {
		if _, err := os.Stat(path); err == nil {
			now := time.Now()
			_ = os.Chtimes(path, now, now) // keep files in use
			c.mu.Unlock()
			return path, nil
		}
		job = &fileJob{done: make(chan struct{})}
		if c.jobs == nil {
			c.jobs = make(map[string]*fileJob)
		}
		c.jobs[name] = job
		go c.run(name, path, job, resolve)
	}
	c.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-job.done:
		return path, job.err
	case <-timer.C:
		return "", errStillFetching
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (c *fileCache) run(name, path string, job *fileJob, resolve func(context.Context) (string, error)) {
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	c.removeOld()
	size, err := c.fetch(ctx, path, resolve)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		slog.Warn("file fetch failed", "file", name[:12], "duration", elapsed, "err", err)
	} else {
		slog.Info("file fetched", "file", name[:12], "bytes", size, "duration", elapsed)
	}

	// A failed job is forgotten, so the next request starts a new one.
	c.mu.Lock()
	delete(c.jobs, name)
	c.mu.Unlock()
	job.err = err
	close(job.done)
}

func (c *fileCache) fetch(ctx context.Context, path string, resolve func(context.Context) (string, error)) (int64, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return 0, err
	}
	url, err := resolve(ctx)
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(c.stall, func() { cancel(fmt.Errorf("no data for %s", c.stall)) })
	defer stalled.Stop()

	size, err := c.transfer(ctx, url, path, func() { stalled.Reset(c.stall) })
	if err != nil && ctx.Err() != nil {
		err = fmt.Errorf("transfer aborted: %w", context.Cause(ctx))
	}
	return size, err
}

// transfer writes url to path; path only appears once the file is complete.
func (c *fileCache) transfer(ctx context.Context, url, path string, progress func()) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	if resp.ContentLength > c.maxBytes {
		return 0, fmt.Errorf("file exceeds max size")
	}
	body := bufio.NewReader(progressReader{resp.Body, progress})
	prefix, err := body.Peek(512)
	if err != nil && err != io.EOF {
		return 0, err
	}
	if err := RejectHTMLResponse(resp.Header.Get("Content-Type"), prefix); err != nil {
		return 0, err
	}

	part := strings.TrimSuffix(path, doneSuffix) + partSuffix
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	size, err := io.Copy(f, io.LimitReader(body, c.maxBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
	case size > c.maxBytes:
		err = fmt.Errorf("file exceeds max size")
	case size == 0:
		err = fmt.Errorf("upstream sent an empty file")
	default:
		err = os.Rename(part, path)
	}
	if err != nil {
		_ = os.Remove(part)
		return 0, err
	}
	return size, nil
}

// removeOld deletes files not used for the retention time.
func (c *fileCache) removeOld() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); ext != doneSuffix && ext != partSuffix {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > c.retention {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}

type progressReader struct {
	r        io.Reader
	progress func()
}

func (p progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.progress()
	}
	return n, err
}
