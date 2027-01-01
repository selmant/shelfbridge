package sources

import (
	"context"
	"log/slog"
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
	mu     sync.Mutex
	states map[string]MirrorState
}

func NewHealth() *Health {
	return &Health{states: make(map[string]MirrorState)}
}

// Report records the outcome of talking to a mirror and logs changes.
func (h *Health) Report(source model.SourceName, mirror string, ok bool, reason string) {
	if h == nil {
		return
	}
	key := string(source) + "|" + mirror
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

// Usable returns the mirrors not known to be down, in their configured
// order. If every mirror is down it returns them all, so a stale verdict can
// never leave a source without anything to try.
func (h *Health) Usable(source model.SourceName, mirrors []string) []string {
	if h == nil {
		return mirrors
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(mirrors))
	for _, m := range mirrors {
		if st, known := h.states[string(source)+"|"+m]; known && !st.OK {
			continue
		}
		out = append(out, m)
	}
	if len(out) == 0 {
		return mirrors
	}
	return out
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

// AnyUsable is false only when mirrors are known and all of them are down.
func (h *Health) AnyUsable() bool {
	states := h.Snapshot()
	if len(states) == 0 {
		return true
	}
	for _, st := range states {
		if st.OK {
			return true
		}
	}
	return false
}

// MirrorChecker is implemented by sources that can probe their mirrors.
type MirrorChecker interface {
	CheckMirrors(ctx context.Context)
}

// RunHealthChecks probes all mirrors now and then every interval until ctx
// ends. An interval of zero or less disables the checks.
func RunHealthChecks(ctx context.Context, registry Registry, health *Health, interval, timeout time.Duration) {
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
				cctx, cancel := context.WithTimeout(ctx, timeout)
				defer cancel()
				checker.CheckMirrors(cctx)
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
