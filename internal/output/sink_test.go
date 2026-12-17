package output_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/output"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// fakeSink is the pure-Go PoseSink fake used across tests.
type fakeSink struct {
	mu    sync.Mutex
	sents []pose.Pose6DoF
	err   error
}

func (f *fakeSink) Send(_ context.Context, p pose.Pose6DoF) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sents = append(f.sents, p)
	return nil
}

func (f *fakeSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sents)
}

var _ output.PoseSink = (*fakeSink)(nil)

func TestFakeSink(t *testing.T) {
	var sink output.PoseSink = &fakeSink{}
	p := pose.Pose6DoF{Yaw: 0.5}
	if err := sink.Send(context.Background(), p); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := sink.(*fakeSink).count(); got != 1 {
		t.Errorf("sent count = %d, want 1", got)
	}
}

func TestFakeSinkErrorPropagation(t *testing.T) {
	want := errors.New("sink down")
	var sink output.PoseSink = &fakeSink{err: want}
	if err := sink.Send(context.Background(), pose.Pose6DoF{}); !errors.Is(err, want) {
		t.Errorf("Send err = %v, want %v", err, want)
	}
}
