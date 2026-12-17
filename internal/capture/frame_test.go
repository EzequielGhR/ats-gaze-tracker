package capture_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/capture"
)

// fakeSource is the pure-Go FrameSource fake used across tests (PLAN.md §7).
type fakeSource struct {
	frames []capture.Frame
	i      int
	err    error
}

func (f *fakeSource) Next(ctx context.Context) (capture.Frame, error) {
	if err := ctx.Err(); err != nil {
		return capture.Frame{}, err
	}
	if f.err != nil {
		return capture.Frame{}, f.err
	}
	if f.i >= len(f.frames) {
		return capture.Frame{}, errors.New("fakeSource: exhausted")
	}
	f.i++
	return f.frames[f.i-1], nil
}

func TestFrameSourceFake(t *testing.T) {
	base := time.Now()
	src := &fakeSource{frames: []capture.Frame{
		{Data: []byte{1, 2, 3}, Width: 1, Height: 1, Timestamp: base, Seq: 0},
		{Data: []byte{4, 5, 6}, Width: 1, Height: 1, Timestamp: base.Add(time.Millisecond), Seq: 1},
	}}

	var got []capture.Frame
	for range 2 {
		f, err := src.Next(context.Background())
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		got = append(got, f)
	}
	if len(got) != 2 {
		t.Fatalf("got %d frames, want 2", len(got))
	}
	// Metadata passes through unchanged and in order (PLAN.md §4).
	if got[0].Seq != 0 || got[1].Seq != 1 {
		t.Errorf("Seq out of order: %d, %d", got[0].Seq, got[1].Seq)
	}
	if !got[1].Timestamp.After(got[0].Timestamp) {
		t.Errorf("timestamps not monotonic: %v then %v", got[0].Timestamp, got[1].Timestamp)
	}
	if _, err := src.Next(context.Background()); err == nil {
		t.Error("exhausted source returned no error")
	}
}

func TestFrameSourceContextCancellation(t *testing.T) {
	src := &fakeSource{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := src.Next(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Next err = %v, want context.Canceled", err)
	}
}
