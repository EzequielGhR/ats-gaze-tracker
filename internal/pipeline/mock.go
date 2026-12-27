package pipeline

import (
	"context"
	"math"
	"sync/atomic"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/capture"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// This file holds the M0 placeholder implementations that let the pipeline run
// without hardware (PLAN.md §5 M0, §7). The real V4L2 capture and ONNX
// inference replace them in M2; the mocks keep the stage shapes honest.

// MockFrameSource produces synthetic frames at a fixed fps.
//
// It recycles a ring of 4 RGB24 buffers (PLAN.md §4 frame pooling): buffer
// contents are meaningless, and a queued frame's buffer is never overwritten
// while queued as long as the ring is larger than the sum of queue capacities
// (4 > 2+1+1 for the default config). MaxFrames limits production for tests;
// 0 means unlimited.
type MockFrameSource struct {
	w, h, fps int
	max       int // 0 = unlimited
	buffers   [][]byte
	seq       atomic.Uint64
	ticker    *time.Ticker
}

// NewMockFrameSource returns a source producing w×h RGB24 frames at fps.
func NewMockFrameSource(w, h, fps, maxFrames int) *MockFrameSource {
	buffers := make([][]byte, 4)
	for i := range buffers {
		buffers[i] = make([]byte, w*h*3)
	}
	return &MockFrameSource{w: w, h: h, fps: fps, max: maxFrames, buffers: buffers, ticker: time.NewTicker(time.Second / time.Duration(fps))}
}

// Next implements capture.FrameSource. It blocks until the next tick or ctx
// done; once MaxFrames is reached it blocks until ctx is done, so the pipeline
// drains and Run returns when the caller cancels.
func (m *MockFrameSource) Next(ctx context.Context) (capture.Frame, error) {
	if m.max > 0 && int(m.seq.Load()) >= m.max {
		<-ctx.Done()
		return capture.Frame{}, ctx.Err()
	}
	select {
	case <-ctx.Done():
		return capture.Frame{}, ctx.Err()
	case <-m.ticker.C:
	}
	seq := m.seq.Add(1) - 1
	return capture.Frame{
		Data:      m.buffers[seq%uint64(len(m.buffers))],
		Width:     m.w,
		Height:    m.h,
		Timestamp: time.Now(),
		Seq:       seq,
	}, nil
}

// Close releases the ticker.
func (m *MockFrameSource) Close() { m.ticker.Stop() }

// MockLandmarkDetector returns a deterministic 478-point pattern derived from
// the frame sequence number: point i sits at (i/478, i/478) with z = seq/1000.
// It allocates a fresh slice per call so queued landmark sets are never
// overwritten while downstream stages own them.
type MockLandmarkDetector struct{ count int }

// NewMockLandmarkDetector returns a detector producing count landmarks per
// frame (478 for FaceMesh parity).
func NewMockLandmarkDetector(count int) *MockLandmarkDetector {
	return &MockLandmarkDetector{count: count}
}

// Detect implements inference.LandmarkDetector.
func (m *MockLandmarkDetector) Detect(_ context.Context, f capture.Frame) ([]inference.Point3D, error) {
	pts := make([]inference.Point3D, m.count)
	z := float64(f.Seq) / 1000
	for i := range pts {
		t := float64(i) / float64(m.count)
		pts[i] = inference.Point3D{X: t, Y: t, Z: z}
	}
	return pts, nil
}

// MockHeadPoseEstimator maps the first landmark to yaw/pitch so the mock
// pipeline produces varying poses: yaw = 2π·x − π, pitch = 2π·y − π.
type MockHeadPoseEstimator struct{}

// Estimate implements pose.HeadPoseEstimator.
func (MockHeadPoseEstimator) Estimate(landmarks []inference.Point3D) (pose.Pose6DoF, error) {
	if len(landmarks) == 0 {
		return pose.Pose6DoF{}, nil
	}
	first := landmarks[0]
	return pose.Pose6DoF{
		Yaw:   2*math.Pi*first.X - math.Pi,
		Pitch: 2*math.Pi*first.Y - math.Pi,
	}, nil
}
