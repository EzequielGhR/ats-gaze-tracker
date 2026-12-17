// Package capture defines the frame-source seam (PLAN.md §3). Everything
// downstream consumes Frames from a FrameSource, so the real V4L2 grabber (M2)
// and pure-Go test fakes are interchangeable.
package capture

import (
	"context"
	"time"
)

// Frame is one RGB24 image plus capture metadata.
//
// Timestamp and Seq are set exactly once, by the FrameSource, and must be
// passed through unchanged by every downstream stage (PLAN.md §4): fusion
// computes dt from capture timestamps, never from inference-completion time.
type Frame struct {
	Data      []byte // RGB24, row-major, no stride padding
	Width     int
	Height    int
	Timestamp time.Time // monotonic; set at capture, never overwritten downstream
	Seq       uint64    // for drop detection / latency measurement
}

// FrameSource yields frames. Buffer ownership transfers with each Frame: the
// producer recycles a frame's buffer only once the pipeline stage that owns it
// has consumed it (buffer pooling, PLAN.md §4).
type FrameSource interface {
	Next(ctx context.Context) (Frame, error)
}
