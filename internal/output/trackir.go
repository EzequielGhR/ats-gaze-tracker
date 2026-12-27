package output

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net"
	"strconv"
	"sync/atomic"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// AxisInversion holds the per-axis sign inversion flags (PLAN.md §3):
// inversions are config ([axes] in default.toml), never hardcoded.
type AxisInversion struct {
	X, Y, Z          bool
	Yaw, Pitch, Roll bool
}

// TrackIRSender is the OpenTrack UDP sink: the ONLY place internal poses
// become the TrackIR wire format (PLAN.md §3) — a 48-byte datagram of six
// little-endian float64 in wire order X, Y, Z, Yaw, Pitch, Roll, translation
// in centimeters, angles in degrees.
//
// Internal angles are radians (pose.Pose6DoF); the rad→deg conversion happens
// here and nowhere else. X/Y/Z are already centimeters internally and pass
// through. Poses with any non-finite field are rejected with an error rather
// than sent: OpenTrack drops datagrams containing NaN/Inf (PLAN.md §3).
//
// Send is synchronous — one datagram per call, written straight to the socket.
// Latest-state coalescing under load is provided by the bounded drop-oldest
// queue in front of the sender (pipeline posesQ, PLAN.md §4), so Send never
// queues internally.
type TrackIRSender struct {
	conn net.Conn
	inv  AxisInversion
	sent atomic.Uint64
}

var _ PoseSink = (*TrackIRSender)(nil)

// NewTrackIRSender resolves host:port and dials it for UDP. The returned
// sender applies the given axis inversions on every pose it encodes.
func NewTrackIRSender(host string, port int, inv AxisInversion) (*TrackIRSender, error) {
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return nil, fmt.Errorf("output: resolve %s:%d: %w", host, port, err)
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return nil, fmt.Errorf("output: dial udp %s:%d: %w", host, port, err)
	}
	return &TrackIRSender{conn: conn, inv: inv}, nil
}

// Send implements output.PoseSink. ctx is accepted for interface conformance
// but unused: the write is synchronous and unbuffered. Non-finite poses are
// rejected (OpenTrack would drop them anyway); the caller decides how to react.
func (s *TrackIRSender) Send(_ context.Context, p pose.Pose6DoF) error {
	if !finitePose(p) {
		return fmt.Errorf("output: refusing non-finite pose: %+v", p)
	}
	if _, err := s.conn.Write(encodePose(p, s.inv)); err != nil {
		return fmt.Errorf("output: write udp: %w", err)
	}
	s.sent.Add(1)
	return nil
}

// Sent reports how many datagrams have been written to the socket.
func (s *TrackIRSender) Sent() uint64 { return s.sent.Load() }

// Close releases the underlying UDP connection.
func (s *TrackIRSender) Close() error { return s.conn.Close() }

// finitePose reports whether every field of p is a finite float.
func finitePose(p pose.Pose6DoF) bool {
	for _, v := range [6]float64{p.X, p.Y, p.Z, p.Yaw, p.Pitch, p.Roll} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// encodePose renders p into the 48-byte TrackIR wire format: six
// little-endian float64 in wire order X, Y, Z, Yaw, Pitch, Roll; translation
// in centimeters, angles in degrees (PLAN.md §3). Axis inversions are applied
// here — the only place they exist.
func encodePose(p pose.Pose6DoF, inv AxisInversion) []byte {
	vals := [6]float64{
		signed(p.X, inv.X),
		signed(p.Y, inv.Y),
		signed(p.Z, inv.Z),
		signed(p.Yaw, inv.Yaw) * 180 / math.Pi,
		signed(p.Pitch, inv.Pitch) * 180 / math.Pi,
		signed(p.Roll, inv.Roll) * 180 / math.Pi,
	}
	var buf [48]byte
	for i, v := range vals {
		binary.LittleEndian.PutUint64(buf[i*8:(i+1)*8], math.Float64bits(v))
	}
	return buf[:]
}

// signed returns v, negated when invert is set.
func signed(v float64, invert bool) float64 {
	if invert {
		return -v
	}
	return v
}
