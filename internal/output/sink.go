// Package output defines the sink seam (PLAN.md §3): implementations behind
// PoseSink are the ONLY place that converts internal poses to the TrackIR wire
// format (X, Y, Z in centimeters; Yaw, Pitch, Roll in degrees; 48-byte
// little-endian float64 datagram).
package output

import (
	"context"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// PoseSink consumes head poses. The OpenTrack UDP sender (M1) implements this;
// it must reject non-finite poses rather than send them — OpenTrack drops
// datagrams containing NaN/Inf (PLAN.md §3) — and coalesces to latest-state
// when saturated (PLAN.md §4).
type PoseSink interface {
	Send(ctx context.Context, p pose.Pose6DoF) error
}
