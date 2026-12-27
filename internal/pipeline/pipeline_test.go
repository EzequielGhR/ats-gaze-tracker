package pipeline_test

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/config"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pipeline"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

func loadTestConfig(t *testing.T, fps, framesCap, pointsCap, posesCap int) *config.Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "[capture]\ndevice = \"mock\"\nwidth = 16\nheight = 16\nfps = " + strconv.Itoa(fps) + "\n\n" +
		"[pipeline]\ncapture_to_inference = " + strconv.Itoa(framesCap) + "\n" +
		"inference_to_pose = " + strconv.Itoa(pointsCap) + "\n" +
		"pose_to_output = " + strconv.Itoa(posesCap) + "\n\n" +
		"[latency]\nbudget_ms = 50\n\n" +
		"[output]\nhost = \"127.0.0.1\"\nport = 4242\n\n" +
		"[axes]\ninvert_x = false\ninvert_y = false\ninvert_z = false\n" +
		"invert_yaw = false\ninvert_pitch = false\ninvert_roll = false\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(discardWriter{}, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// countingSink optionally delays each Send to simulate a slow output stage.
type countingSink struct {
	n     atomic.Uint64
	delay time.Duration
}

func (s *countingSink) Send(context.Context, pose.Pose6DoF) error {
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	s.n.Add(1)
	return nil
}

// TestPipelineEndToEnd runs the full mock graph: every frame produced by the
// source must arrive at the sink, and Run must return promptly on cancellation.
func TestPipelineEndToEnd(t *testing.T) {
	const fps = 1000
	const maxFrames = 200
	cfg := loadTestConfig(t, fps, 64, 64, 64)

	src := pipeline.NewMockFrameSource(16, 16, fps, maxFrames)
	defer src.Close()
	sink := &countingSink{}
	p := pipeline.New(discardLogger(), cfg, src,
		pipeline.NewMockLandmarkDetector(478),
		pipeline.MockHeadPoseEstimator{},
		sink)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()

	// Wait until every frame has flowed through, then stop the pipeline.
	deadline := time.After(5 * time.Second)
	for sink.n.Load() < maxFrames {
		select {
		case <-done:
			t.Fatalf("Run returned early with %d/%d poses", sink.n.Load(), maxFrames)
		case <-deadline:
			t.Fatalf("timed out with %d/%d poses", sink.n.Load(), maxFrames)
		default:
			time.Sleep(time.Millisecond)
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	if got := sink.n.Load(); got != maxFrames {
		t.Fatalf("sink received %d poses, want %d", got, maxFrames)
	}
}

// TestPipelineDropsUnderLoad proves the drop-oldest queues engage when the
// producer outruns the consumer: the capture→inference queue must record drops.
func TestPipelineDropsUnderLoad(t *testing.T) {
	const fps = 100_000 // producer far outpaces the sleeping sink
	cfg := loadTestConfig(t, fps, 1, 1, 1)

	src := pipeline.NewMockFrameSource(16, 16, fps, 0) // unlimited
	defer src.Close()
	sink := &countingSink{delay: time.Millisecond}
	p := pipeline.New(discardLogger(), cfg, src,
		pipeline.NewMockLandmarkDetector(8),
		pipeline.MockHeadPoseEstimator{},
		sink)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()

	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}

	drops := p.Drops()
	if drops[1] == 0 {
		t.Fatal("expected drops on the capture→inference queue under load")
	}
}

// TestPipelineGracefulShutdown stops an unlimited source mid-run; Run must
// return and drain what was already in flight.
func TestPipelineGracefulShutdown(t *testing.T) {
	const fps = 1000
	cfg := loadTestConfig(t, fps, 4, 4, 4)

	src := pipeline.NewMockFrameSource(16, 16, fps, 0)
	defer src.Close()
	sink := &countingSink{}
	p := pipeline.New(discardLogger(), cfg, src,
		pipeline.NewMockLandmarkDetector(8),
		pipeline.MockHeadPoseEstimator{},
		sink)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.Run(ctx) }()

	time.Sleep(50 * time.Millisecond) // let some frames flow
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	if sink.n.Load() == 0 {
		t.Fatal("no poses reached the sink before shutdown")
	}
}
