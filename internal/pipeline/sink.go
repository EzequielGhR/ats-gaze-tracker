package pipeline

import (
	"context"
	"log/slog"
	"sync/atomic"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// LoggingSink is the M0 output stage: it counts poses and logs each one at
// debug level. The real OpenTrack UDP sender replaces it in M1.
type LoggingSink struct {
	logger *slog.Logger
	sent   atomic.Uint64
}

// NewLoggingSink returns a sink that logs poses to logger.
func NewLoggingSink(logger *slog.Logger) *LoggingSink {
	return &LoggingSink{logger: logger}
}

// Send implements output.PoseSink.
func (s *LoggingSink) Send(_ context.Context, p pose.Pose6DoF) error {
	n := s.sent.Add(1)
	s.logger.Debug("pose sent", "n", n,
		"x", p.X, "y", p.Y, "z", p.Z,
		"yaw", p.Yaw, "pitch", p.Pitch, "roll", p.Roll)
	return nil
}

// Sent reports how many poses have been sent.
func (s *LoggingSink) Sent() uint64 { return s.sent.Load() }
