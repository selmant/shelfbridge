package sources

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"sort"
	"sync"
	"time"

	"github.com/selmant/shelfbridge/internal/metrics"
	"github.com/selmant/shelfbridge/internal/model"
)

// MirrorState is the last known condition of one mirror of one source.
type MirrorState struct {
	Source    model.SourceName
	Mirror    string
	OK        bool
	Reason    string
	CheckedAt time.Time
}

// Health remembers which mirrors answered usefully. It is fed by the
// periodic checks and by every real search. A nil *Health is valid and
// tracks nothing.
type Health struct {
	mu      sync.Mutex
	states  map[string]MirrorState
	mirrors map[model.SourceName][]string
}

func NewHealth() *Health {
	return &Health{states: make(map[string]MirrorState), mirrors: make(map[model.SourceName][]string)}
}

// Register tells which mirrors a source has, so that AnyUsable knows about
// those nothing was reported for yet.
func (h *Health) Register(source model.SourceName, mirrors []string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.mirrors[source] = mirrors
}

// MirrorName is a configured mirror URL as it may be shown: without the
// credentials it can contain.
func MirrorName(mirror string) string {
	u, err := url.Parse(mirror)
	if err != nil {
		return "(invalid mirror URL)"
	}
	return RedactURL(u)
}

// StripURL removes the request URL that http.Client puts into its errors: it
// carries search terms and one-time download keys, and the text ends up in
// logs, in HTTP responses and on the public /ready page.
func StripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// Report records the outcome of talking to a mirror and logs changes.
func (h *Health) Report(source model.SourceName, mirror string, ok bool, reason string) {
	if h == nil {
		return
	}
	key := string(source) + "|" + mirror
	mirror = MirrorName(mirror) // the state is public: /ready, /metrics
	h.mu.Lock()
	prev, known := h.states[key]
	h.states[key] = MirrorState{Source: source, Mirror: mirror, OK: ok, Reason: reason, CheckedAt: time.Now()}
	h.mu.Unlock()

	up := 0.0
	if ok {
		up = 1
	}
	metrics.MirrorUp.WithLabelValues(string(source), mirror).Set(up)

	switch {
	case !ok && (!known || prev.OK):
		slog.Warn("mirror down", "source", source, "mirror", mirror, "reason", reason)
	case ok && known && !prev.OK:
		slog.Info("mirror back up", "source", source, "mirror", mirror)
	case ok && !known:
		slog.Info("mirror up", "source", source, "mirror", mirror)
	}
}

// Ordered returns all mirrors, those known to be down last and otherwise in
// their configured order. Down mirrors stay in the list because the verdict
// can be stale: they are the last resort when the others fail.
func (h *Health) Ordered(source model.SourceName, mirrors []string) []string {
	out := make([]string, 0, len(mirrors))
	var down []string
	for _, m := range mirrors {
		if h.IsDown(source, m) {
			down = append(down, m)
		} else {
			out = append(out, m)
		}
	}
	return append(out, down...)
}

// IsDown reports whether the mirror is known to be down.
func (h *Health) IsDown(source model.SourceName, mirror string) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st, known := h.states[string(source)+"|"+mirror]
	return known && !st.OK
}

// Conclusive reports whether a mirror asked since start can be judged by its
// outcome. It cannot if the caller gave up, or if the search ran out of time
// that other mirrors had mostly used.
func Conclusive(ctx context.Context, start time.Time, budget time.Duration) bool {
	switch {
	case ctx.Err() == nil:
		return true
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return time.Since(start) >= budget/2
	default:
		return false
	}
}

// Snapshot returns every known state, ordered by source and mirror.
func (h *Health) Snapshot() []MirrorState {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	out := make([]MirrorState, 0, len(h.states))
	for _, st := range h.states {
		out = append(out, st)
	}
	h.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Mirror < out[j].Mirror
	})
	return out
}

// AnyUsable is false only when every mirror of every given source is known to
// be down.
func (h *Health) AnyUsable(enabled []model.SourceName) bool {
	if h == nil || len(enabled) == 0 {
		return true
	}
	for _, source := range enabled {
		h.mu.Lock()
		mirrors := h.mirrors[source]
		h.mu.Unlock()
		if len(mirrors) == 0 {
			return true
		}
		for _, m := range mirrors {
			if !h.IsDown(source, m) {
				return true
			}
		}
	}
	return false
}

// MirrorChecker is implemented by sources that can probe their mirrors. Each
// mirror gets its own time limit, so one that hangs cannot use up the time of
// the others.
type MirrorChecker interface {
	CheckMirrors(ctx context.Context)
}

// RunHealthChecks probes all mirrors now and then every interval until ctx
// ends. An interval of zero or less disables the checks.
func RunHealthChecks(ctx context.Context, registry Registry, health *Health, interval time.Duration) {
	if interval <= 0 || health == nil {
		return
	}
	check := func() {
		var wg sync.WaitGroup
		for _, src := range registry.Searchers {
			checker, ok := src.(MirrorChecker)
			if !ok {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				checker.CheckMirrors(ctx)
			}()
		}
		wg.Wait()
		up, down := 0, 0
		for _, st := range health.Snapshot() {
			if st.OK {
				up++
			} else {
				down++
			}
		}
		slog.Info("mirror check done", "up", up, "down", down)
	}
	check()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

// IsChallengePage reports whether a mirror answered with an anti-bot
// interstitial (a page that wants a browser to run JavaScript) instead of
// content. ShelfBridge does not try to pass these.
func IsChallengePage(status int, body []byte) bool {
	if status != 503 && status != 403 && status < 510 {
		return false
	}
	return challengeTitleRe.MatchString(PageTitle(body))
}
