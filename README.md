# ats-gaze-tracker

Head-movement tracker (Phase 1) and eye-gaze tracker (Phase 2) for American
Truck Simulator on Linux. Written in Go: a webcam tracks your head, poses are
sent as TrackIR-style UDP datagrams to OpenTrack, and OpenTrack drives the
in-game camera look. Phase 2 will add eye gaze (iris landmarks + calibration).

**Status:** early implementation — M0 (skeleton & observability) complete, M1
code complete (TrackIR UDP output + verification toy), empirical verification
against OpenTrack/ATS pending. [PLAN.md](PLAN.md) is the formalized plan:
data contracts, threading model, milestones and acceptance criteria.

## Requirements

- Linux — capture uses V4L2; it sits behind an interface so another platform
  could be added later without refactoring
- Go 1.24+
- OpenTrack, listening for TrackIR-style UDP datagrams (default port 4242;
  see `[output]` in `configs/default.toml`)
- Your user in the `video` group for webcam access
- M2 (real head tracking) additionally needs a CGO toolchain and the ONNX
  Runtime shared library — cgo is isolated in `internal/inference` so the rest
  of the codebase stays portable and testable

## Build & run

```sh
go build ./cmd/tracker ./cmd/trackir-sender

# run the pipeline (current state: mock capture/inference/pose, real UDP output)
go run ./cmd/tracker --config configs/default.toml --verbose

# M1 verification toy: sine-sweep poses to confirm the wire format empirically
go run ./cmd/trackir-sender --config configs/default.toml --hz 0.5 --amplitude 30
```

`--verbose` enables per-stage latency and drop-count logging (slog, debug
level). Configuration is strict TOML with **no silent defaults**: the loader
errors on any missing key (presence enforced with pointer fields, so a
legitimate `false`/`0.0` is never confused with an absent key), which means
every tunable lives in `configs/default.toml`.

## Architecture

Pipeline (PLAN.md §4) — every hop is a bounded, drop-oldest queue; stage
senders never block, so the pipeline cannot accumulate stale-frame lag or UDP
bursts:

```
[capture] --queue--> [inference] --queue--> [pose] --queue--> [output/UDP]
```

| Package | Role | State |
|---|---|---|
| `internal/capture` | V4L2 frame grabber (`FrameSource` seam) | mock until M2 |
| `internal/inference` | ONNX Runtime wrapper — the only cgo package | contracts + fakes until M2 |
| `internal/pose` | Kabsch head pose (`HeadPoseEstimator` seam) | mock until M2 |
| `internal/gaze` | Phase 2 eye-gaze estimation | stub until M4 |
| `internal/fusion` | One-Euro filtering, blending, deadzones | planned (M3) |
| `internal/output` | TrackIR UDP sender — the only wire-format boundary | implemented (M1) |
| `internal/config` | strict TOML loader | implemented |
| `internal/pipeline` | stage graph + bounded drop-oldest queues | implemented |

Wire format (enforced once, at `internal/output`): 48-byte datagram, six
little-endian float64 in order **X, Y, Z, Yaw, Pitch, Roll**; translation in
centimeters, angles in degrees. Internal math uses radians; the rad→deg
conversion happens only at the boundary. Non-finite poses are rejected rather
than sent (OpenTrack drops datagrams containing NaN/Inf). Per-axis sign
inversions are config, never hardcoded.

## Testing

```sh
go test ./...
```

All tests run without hardware — no camera, no ONNX `.so`: every dependency
sits behind an interface with pure-Go fakes (PLAN.md §7).

## Roadmap

M0 skeleton & observability — done · M1 fake output & plumbing — code done,
empirical verification pending · M2 head-tracking MVP · M3 playability &
smoothing · M4 eye tracking. Details and acceptance criteria in PLAN.md §5.

## Credits

- Most of the code has been written by a coding agent: **Qwen4 35b A3B** running on OpenCode. I just review, manage the commit tree and do small re-writes
