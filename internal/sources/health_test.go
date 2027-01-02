package sources

import (
	"context"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/selmant/shelfbridge/internal/model"
)

func TestHealthOrdersDownMirrorsLast(t *testing.T) {
	h := NewHealth()
	mirrors := []string{"https://a", "https://b", "https://c"}

	if got := h.Ordered(model.SourceLibgen, mirrors); !reflect.DeepEqual(got, mirrors) {
		t.Fatalf("unknown mirrors must keep their order, got %v", got)
	}
	h.Report(model.SourceLibgen, "https://a", false, "HTTP 500")
	h.Report(model.SourceLibgen, "https://b", true, "")
	if got := h.Ordered(model.SourceLibgen, mirrors); !reflect.DeepEqual(got, []string{"https://b", "https://c", "https://a"}) {
		t.Fatalf("got %v", got)
	}
	// The same mirror under another source is tracked separately.
	if got := h.Ordered(model.SourceZLib, mirrors); !reflect.DeepEqual(got, mirrors) {
		t.Fatalf("got %v", got)
	}
	h.Report(model.SourceLibgen, "https://a", true, "")
	if got := h.Ordered(model.SourceLibgen, mirrors); !reflect.DeepEqual(got, mirrors) {
		t.Fatalf("recovered mirror not back in its place: %v", got)
	}
}

func TestAnyUsable(t *testing.T) {
	h := NewHealth()
	both := []model.SourceName{model.SourceLibgen, model.SourceAnnas}
	h.Register(model.SourceLibgen, []string{"https://a", "https://c"})
	h.Report(model.SourceLibgen, "https://a", false, "down")
	if !h.AnyUsable(both[:1]) {
		t.Fatal("a mirror nothing is known about must count as usable")
	}
	h.Register(model.SourceLibgen, []string{"https://a"})
	h.Report(model.SourceLibgen, "https://a", false, "down")
	if h.AnyUsable(both[:1]) {
		t.Fatal("the only source has no mirror that is up")
	}
	if !h.AnyUsable(both) {
		t.Fatal("a source nothing is known about must count as usable")
	}
	h.Register(model.SourceAnnas, []string{"https://b"})
	h.Report(model.SourceAnnas, "https://b", false, "down")
	if h.AnyUsable(both) {
		t.Fatal("every source is down")
	}
}

func TestHealthHidesCredentials(t *testing.T) {
	h := NewHealth()
	h.Report(model.SourceLibgen, "https://bob:hunter2@a", false, "down")
	if got := h.Snapshot()[0].Mirror; got != "https://a" {
		t.Fatalf("mirror shown as %q", got)
	}
	if got := MirrorName("https://bob:hunter^2@a"); strings.Contains(got, "hunter") {
		t.Fatalf("unparsable mirror shown as %q", got)
	}
	if !h.IsDown(model.SourceLibgen, "https://bob:hunter2@a") {
		t.Fatal("state not found under the configured URL")
	}
}

func TestConclusive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	if !Conclusive(context.Background(), time.Now(), time.Minute) {
		t.Error("an answer in time is conclusive")
	}
	if !Conclusive(ctx, time.Now().Add(-time.Minute), time.Minute) {
		t.Error("a mirror that used up the search time is down")
	}
	if Conclusive(ctx, time.Now(), time.Minute) {
		t.Error("a mirror asked at the very end cannot be judged")
	}
	gone, leave := context.WithCancel(context.Background())
	leave()
	if Conclusive(gone, time.Now().Add(-time.Minute), time.Minute) {
		t.Error("a client that hangs up says nothing about the mirror")
	}
}

func TestNilHealthIsHarmless(t *testing.T) {
	var h *Health
	h.Report(model.SourceLibgen, "https://a", false, "x")
	if got := h.Ordered(model.SourceLibgen, []string{"https://a"}); len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	if !h.AnyUsable([]model.SourceName{model.SourceLibgen}) || h.Snapshot() != nil {
		t.Fatal("nil health must report nothing and stay usable")
	}
}

type fakeChecker struct{ calls atomic.Int32 }

func (f *fakeChecker) Name() model.SourceName { return model.SourceStub }
func (f *fakeChecker) Search(context.Context, Query) ([]model.Release, error) {
	return nil, nil
}
func (f *fakeChecker) CheckMirrors(context.Context) { f.calls.Add(1) }

func TestRunHealthChecksRunsAtStartAndStops(t *testing.T) {
	fc := &fakeChecker{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunHealthChecks(ctx, Registry{Searchers: []Searcher{fc}}, NewHealth(), time.Hour)
		close(done)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for fc.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if fc.calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1 at startup", fc.calls.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunHealthChecks did not stop")
	}

	RunHealthChecks(context.Background(), Registry{Searchers: []Searcher{fc}}, NewHealth(), 0)
	if fc.calls.Load() != 1 {
		t.Fatal("interval 0 must disable the checks")
	}
}
