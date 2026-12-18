package output_test

import (
	"context"
	"encoding/binary"
	"math"
	"net"
	"testing"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/output"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// udpListener binds an ephemeral 127.0.0.1 UDP port so wire-format tests can
// assert on the actual datagrams the sender produces — no mocks in the path.
func udpListener(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func senderTo(t *testing.T, listener *net.UDPConn, inv output.AxisInversion) *output.TrackIRSender {
	t.Helper()
	s, err := output.NewTrackIRSender("127.0.0.1", listener.LocalAddr().(*net.UDPAddr).Port, inv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// readDatagram reads exactly one datagram, failing the test if none arrives.
func readDatagram(t *testing.T, listener *net.UDPConn) []byte {
	t.Helper()
	if err := listener.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	n, _, err := listener.ReadFrom(buf)
	if err != nil {
		t.Fatalf("read datagram: %v", err)
	}
	return buf[:n]
}

// decodeDatagram decodes the TrackIR wire format: six little-endian float64
// in order X, Y, Z, Yaw, Pitch, Roll (PLAN.md §3).
func decodeDatagram(t *testing.T, b []byte) [6]float64 {
	t.Helper()
	if len(b) != 48 {
		t.Fatalf("datagram length = %d, want 48", len(b))
	}
	var vals [6]float64
	for i := range vals {
		vals[i] = math.Float64frombits(binary.LittleEndian.Uint64(b[i*8 : (i+1)*8]))
	}
	return vals
}

func assertField(t *testing.T, name string, i int, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("wire field %d (%s) = %v, want %v", i, name, got, want)
	}
}

// setField sets the i-th pose field (wire order X, Y, Z, Yaw, Pitch, Roll).
func setField(p *pose.Pose6DoF, i int, v float64) {
	switch i {
	case 0:
		p.X = v
	case 1:
		p.Y = v
	case 2:
		p.Z = v
	case 3:
		p.Yaw = v
	case 4:
		p.Pitch = v
	case 5:
		p.Roll = v
	}
}

func TestTrackIRSendWireFormat(t *testing.T) {
	l := udpListener(t)
	s := senderTo(t, l, output.AxisInversion{})
	p := pose.Pose6DoF{X: 1.5, Y: -2.5, Z: 30, Yaw: math.Pi / 2, Pitch: -math.Pi / 4, Roll: math.Pi}
	if err := s.Send(context.Background(), p); err != nil {
		t.Fatalf("Send: %v", err)
	}
	vals := decodeDatagram(t, readDatagram(t, l))
	// Wire order X, Y, Z, Yaw, Pitch, Roll; translation passes through in cm,
	// angles convert rad→deg at this boundary only (PLAN.md §3).
	names := [6]string{"X", "Y", "Z", "Yaw", "Pitch", "Roll"}
	want := [6]float64{1.5, -2.5, 30, 90, -45, 180}
	for i := range want {
		assertField(t, names[i], i, vals[i], want[i])
	}
	if got := s.Sent(); got != 1 {
		t.Errorf("Sent() = %d, want 1", got)
	}
}

func TestTrackIRSendInvertsAxes(t *testing.T) {
	l := udpListener(t)
	inv := output.AxisInversion{X: true, Y: true, Z: true, Yaw: true, Pitch: true, Roll: true}
	s := senderTo(t, l, inv)
	p := pose.Pose6DoF{X: 1, Y: 2, Z: 3, Yaw: 0.5, Pitch: -0.25, Roll: 0.125}
	if err := s.Send(context.Background(), p); err != nil {
		t.Fatalf("Send: %v", err)
	}
	vals := decodeDatagram(t, readDatagram(t, l))
	want := [6]float64{-1, -2, -3, -0.5 * 180 / math.Pi, 0.25 * 180 / math.Pi, -0.125 * 180 / math.Pi}
	for i := range want {
		assertField(t, "", i, vals[i], want[i])
	}
}

func TestTrackIRSendRejectsNonFinite(t *testing.T) {
	// OpenTrack drops datagrams containing NaN/Inf, so the sender must reject
	// them instead (PLAN.md §3). Every field must be checked, not just some.
	l := udpListener(t)
	s := senderTo(t, l, output.AxisInversion{})
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for i := range 6 {
			p := pose.Pose6DoF{X: 1, Y: 1, Z: 1, Yaw: 1, Pitch: 1, Roll: 1}
			setField(&p, i, bad)
			if err := s.Send(context.Background(), p); err == nil {
				t.Errorf("field %d = %v: Send succeeded, want rejection", i, bad)
			}
			if got := s.Sent(); got != 0 {
				t.Fatalf("Sent() = %d after rejected pose, want 0", got)
			}
		}
	}
	// Nothing non-finite may reach the wire.
	if err := l.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.ReadFrom(make([]byte, 64)); err == nil {
		t.Fatal("datagram received despite all poses being non-finite")
	}
}

func TestTrackIRSendOneDatagramPerSend(t *testing.T) {
	l := udpListener(t)
	s := senderTo(t, l, output.AxisInversion{})
	for i := range 3 {
		p := pose.Pose6DoF{Yaw: float64(i)}
		if err := s.Send(context.Background(), p); err != nil {
			t.Fatalf("Send %d: %v", i, err)
		}
	}
	for i := range 3 {
		vals := decodeDatagram(t, readDatagram(t, l))
		assertField(t, "Yaw", 3, vals[3], float64(i)*180/math.Pi)
	}
	if got := s.Sent(); got != 3 {
		t.Errorf("Sent() = %d, want 3", got)
	}
}

func TestTrackIRNewRejectsBadPort(t *testing.T) {
	if _, err := output.NewTrackIRSender("127.0.0.1", 99999, output.AxisInversion{}); err == nil {
		t.Fatal("invalid port accepted, want error")
	}
}
