package download

import (
	"bufio"
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/selmant/shelfbridge/internal/sources"
)

const (
	stallTimeout  = time.Minute
	fileRetention = 24 * time.Hour
	doneSuffix    = ".book"
	partSuffix    = ".part"
	maxTransfers  = 8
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
	maxTotal  int64         // all files together; 0 is no limit
	slots     chan struct{} // limits parallel transfers; nil is no limit

	// mu also covers deleting files, so that none disappears between being
	// found and being opened.
	mu       sync.Mutex
	jobs     map[string]*fileJob
	waiting  map[string]int   // requests per file name; these files must stay
	reserved map[string]int64 // announced sizes of running transfers, by path
}

type fileJob struct {
	done chan struct{}
	err  error // set before done is closed
}

// upstream says where a file comes from and what it must be.
type upstream struct {
	resolve func(context.Context) (string, error)
	format  string // expected extension
	md5     string // expected checksum, if known
	// A different checksum is an error and not just worth a warning.
	strictMD5 bool
}

// get opens the complete file for key, starting a transfer if needed and
// waiting for it at most wait.
func (c *fileCache) get(ctx context.Context, key string, wait time.Duration, from upstream) (*os.File, error) {
	sum := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(sum[:])
	path := filepath.Join(c.dir, name+doneSuffix)

	c.mu.Lock()
	job := c.jobs[name]
	if job == nil {
		if f, err := os.Open(path); err == nil {
			now := time.Now()
			_ = os.Chtimes(path, now, now) // keep files in use
			c.mu.Unlock()
			return f, nil
		}
		job = &fileJob{done: make(chan struct{})}
		if c.jobs == nil {
			c.jobs = make(map[string]*fileJob)
		}
		c.jobs[name] = job
		go c.run(name, path, job, from)
	}
	if c.waiting == nil {
		c.waiting = make(map[string]int)
	}
	c.waiting[name]++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.waiting[name]--
		last := c.waiting[name] == 0
		if last {
			delete(c.waiting, name)
		}
		c.mu.Unlock()
		if last {
			c.makeRoom(path) // it could not delete this file until now
		}
	}()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-job.done:
		if job.err != nil {
			return nil, job.err
		}
		return os.Open(path)
	case <-timer.C:
		return nil, errStillFetching
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *fileCache) run(name, path string, job *fileJob, from upstream) {
	if c.slots != nil {
		c.slots <- struct{}{}
		defer func() { <-c.slots }()
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()

	c.removeOld()
	size, err := c.fetch(ctx, path, from)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		slog.Warn("file fetch failed", "file", name[:12], "duration", elapsed, "err", err)
	} else {
		slog.Info("file fetched", "file", name[:12], "bytes", size, "duration", elapsed)
		c.makeRoom(path)
	}

	// A failed job is forgotten, so the next request starts a new one.
	c.mu.Lock()
	delete(c.jobs, name)
	c.mu.Unlock()
	job.err = err
	close(job.done)
}

func (c *fileCache) fetch(ctx context.Context, path string, from upstream) (int64, error) {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return 0, err
	}
	url, err := from.resolve(ctx)
	if err != nil {
		return 0, err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(c.stall, func() { cancel(fmt.Errorf("no data for %s", c.stall)) })
	defer stalled.Stop()

	size, err := c.transfer(ctx, url, path, from, func() { stalled.Reset(c.stall) })
	if err != nil && ctx.Err() != nil {
		err = fmt.Errorf("transfer aborted: %w", context.Cause(ctx))
	}
	return size, err
}

// transfer writes url to path; path only appears once the file is complete.
func (c *fileCache) transfer(ctx context.Context, url, path string, from upstream, progress func()) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, sources.StripURL(err) // the URL can hold a one-time key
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
	prefix = bytes.Clone(prefix) // Peek's result is only valid until the next read
	if err := RejectHTMLResponse(resp.Header.Get("Content-Type"), prefix); err != nil {
		return 0, err
	}

	// A name of its own, in case two processes share the directory.
	f, err := os.CreateTemp(c.dir, strings.TrimSuffix(filepath.Base(path), doneSuffix)+"-*"+partSuffix)
	if err != nil {
		return 0, err
	}
	part := f.Name()
	c.reserve(part, resp.ContentLength)
	defer c.reserve(part, 0)
	c.makeRoom(path)
	sum := md5.New()
	size, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(body, c.maxBytes+1))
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
		err = from.verify(hex.EncodeToString(sum.Sum(nil)), resp.Header.Get("Content-Type"), prefix)
		if err == nil {
			err = os.Rename(part, path)
		}
	}
	if err != nil {
		_ = os.Remove(part)
		return 0, err
	}
	return size, nil
}

// verify keeps error messages and cut-off files out of the cache, where every
// later grab would get them again.
func (u upstream) verify(md5, contentType string, prefix []byte) error {
	if u.md5 != "" && strings.EqualFold(u.md5, md5) {
		return nil
	}
	if u.md5 != "" && u.strictMD5 {
		return fmt.Errorf("upstream sent a different or incomplete file (MD5 %s, expected %s)", md5, strings.ToLower(u.md5))
	}
	if isText(contentType, prefix) && !isTextFormat(u.format) {
		return fmt.Errorf("upstream sent %s, not a %s file", contentType, u.format)
	}
	if u.md5 != "" {
		slog.Warn("fetched file differs from the announced MD5", "md5", md5, "expected", u.md5)
	}
	return nil
}

// checkStorage reports whether files can be written at all.
func (c *fileCache) checkStorage() error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(c.dir, "check-*"+partSuffix)
	if err != nil {
		return err
	}
	_ = f.Close()
	return os.Remove(f.Name())
}

// reserve notes how large the partial file at path will get; 0 ends that.
func (c *fileCache) reserve(path string, size int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if size <= 0 {
		delete(c.reserved, path)
		return
	}
	if c.reserved == nil {
		c.reserved = make(map[string]int64)
	}
	c.reserved[path] = size
}

// makeRoom deletes the files unused for longest until the rest, with running
// transfers at their full size, is under maxTotal. The file at keep and those
// a request waits for stay, even if that means going over the limit.
func (c *fileCache) makeRoom(keep string) {
	if c.maxTotal <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	var total int64
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if ext != doneSuffix && ext != partSuffix {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		p := filepath.Join(c.dir, e.Name())
		total += max(info.Size(), c.reserved[p])
		name := strings.TrimSuffix(e.Name(), doneSuffix)
		if ext == doneSuffix && p != keep && c.waiting[name] == 0 && c.jobs[name] == nil {
			files = append(files, file{p, info.Size(), info.ModTime()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	for _, f := range files {
		if total <= c.maxTotal {
			return
		}
		if os.Remove(f.path) == nil {
			total -= f.size
			slog.Info("cached file removed to stay under CACHE_MAX_BYTES", "file", shortName(f.path), "bytes", f.size)
		}
	}
}

func shortName(path string) string {
	name := filepath.Base(path)
	return name[:min(12, len(name))]
}

// removeOld deletes files not used for the retention time, and partial files
// older than any transfer can be (left by a process that was killed).
func (c *fileCache) removeOld() {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		maxAge := c.retention
		switch filepath.Ext(e.Name()) {
		case doneSuffix:
		case partSuffix:
			maxAge = c.timeout
		default:
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > maxAge {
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
