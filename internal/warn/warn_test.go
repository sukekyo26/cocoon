package warn_test

import (
	"testing"

	"github.com/sukekyo26/cocoon/internal/warn"
)

// TestNilSinkDropsSilently pins the documented contract that a nil *Sink
// silently drops diagnostics so callers need no nil guards.
func TestNilSinkDropsSilently(t *testing.T) {
	t.Parallel()
	var s *warn.Sink
	s.Warn("warn_code", 1)
	s.Info("info_code")
	if got := s.All(); got != nil {
		t.Fatalf("nil Sink.All() = %v, want nil", got)
	}
}

// TestSinkPreservesEmissionOrderAndLevel asserts All() returns diagnostics in
// the order recorded, tagged with the level of the recording method.
func TestSinkPreservesEmissionOrderAndLevel(t *testing.T) {
	t.Parallel()
	s := warn.New()
	s.Warn("a", 1, "x")
	s.Info("b")
	s.Warn("c")

	got := s.All()
	if len(got) != 3 {
		t.Fatalf("len(All()) = %d, want 3", len(got))
	}
	want := []struct {
		level warn.Level
		code  string
		nargs int
	}{
		{warn.LevelWarn, "a", 2},
		{warn.LevelInfo, "b", 0},
		{warn.LevelWarn, "c", 0},
	}
	for i, w := range want {
		if got[i].Level != w.level || got[i].Code != w.code || len(got[i].Args) != w.nargs {
			t.Errorf("All()[%d] = %+v, want level=%d code=%q nargs=%d",
				i, got[i], w.level, w.code, w.nargs)
		}
	}
}

// TestAppendKeepsOrderAndLevel pins that Append puts the other sink's
// diagnostics last, and that a nil sink on either side is fine.
func TestAppendKeepsOrderAndLevel(t *testing.T) {
	t.Parallel()
	a, b := warn.New(), warn.New()
	a.Warn("first")
	b.Info("second")
	b.Warn("third")
	a.Append(b)
	a.Append(nil)
	(*warn.Sink)(nil).Append(b)
	got := a.All()
	if len(got) != 3 || got[0].Code != "first" || got[1].Code != "second" || got[2].Code != "third" ||
		got[1].Level != warn.LevelInfo {
		t.Errorf("All() = %+v, want first, second (info), third", got)
	}
}

// TestReasonBuildsRef checks Reason carries the code and args verbatim for the
// drain site to expand.
func TestReasonBuildsRef(t *testing.T) {
	t.Parallel()
	r := warn.Reason("warn_port_reason_range", "3000-3005:3000-3005")
	if r.Code != "warn_port_reason_range" || len(r.Args) != 1 {
		t.Fatalf("Reason() = %+v", r)
	}
}
