# ats-gaze-tracker — Formalized Plan

Head-movement tracker (Phase 1) and eye-gaze tracker (Phase 2) for American Truck Simulator on Linux.
Written in Go, sends TrackIR-style UDP packets to OpenTrack (port 4242), which drives ATS camera/head look.

**Status:** planning complete, awaiting implementation (switch agents to begin).

**Revision history:**
- Rev 2 (2026-12-16): applied external review feedback — corrected OpenTrack wire format to `X, Y, Z (cm), Yaw, Pitch, Roll (deg)` (verified against opentrack wiki + issue #747); added face-detection/ROI stage to `internal/inference`; frame buffer pooling; control channel design for in-game hotkeys; presence-based config validation via pointer fields; capture-time timestamp propagation.
- Rev 1: initial formalization.

---

## 1. Confirmed decisions

| Decision | Choice | Rationale |
|---|---|---|
| Language | Go 1.24+, CGO required only in `internal/inference` | ORT bindings are cgo; isolate it so the rest stays portable/testable |
| Platform | Linux only (V4L2 capture, OpenTrack UDP) | Keep capture behind an interface so Windows (MediaCapture) could be added later without refactor |
| Face model | MediaPipe FaceMesh, 478 landmarks (refined model includes iris) | One Apache-2.0 model covers Phase 1 (head pose) and Phase 2 (iris). Verify exact ONNX export + input signature during M2 spike; record findings in config |
| Head pose math | Kabsch/orthographic Procrustes first; full PnP (EPnP) as optional later upgrade behind the same `HeadPoseEstimator` interface | ~100 lines, robust for head-rotation range, gives yaw/pitch/roll directly. Translation accuracy is secondary — OpenTrack mouse emulation mostly needs angles |
| Config | TOML, single `configs/default.toml`, **no silent defaults** — loader errors on any *missing* key, checked via pointer fields (`*float64`, `*bool`) so presence ≠ zero-value (legitimate `false`/`0.0` values must pass) | Magic numbers live in config, enforced mechanically |
| Plan location | This file becomes `PLAN.md` at repo root as first implementation step | |

## 2. Repo layout

```
ats-gaze-tracker/
├── PLAN.md                   # this document
├── cmd/
│   ├── tracker/              # main entrypoint: CLI flags, config loading, signal handling, ctx lifecycle
│   └── trackir-sender/       # M1 toy: emits sine-sweep poses to validate OpenTrack byte order/units
├── internal/
│   ├── capture/              # V4L2 frame grabber (own goroutine); interface FrameSource
│   ├── inference/            # ONNX Runtime wrapper (cgo lives HERE only): FaceDetector (BlazeFace/YuNet ROI) + LandmarkDetector (FaceMesh 478); pure-Go fakes for tests
│   ├── pose/                 # Kabsch head pose (Pose6DoF); interface HeadPoseEstimator
│   ├── gaze/                 # Phase 2: ridge regression calibration; Phase 1 no-op stub
│   ├── fusion/               # blending, deadzones, One-Euro filters, pause/recenter state
│   ├── output/               # OpenTrack UDP sender; ONLY place that converts to TrackIR wire format
│   └── config/               # TOML structs, strict validation, atomic hot-reload (fsnotify, later)
├── models/                   # .onnx files, gitignored; fetched by scripts/fetch_models.sh (with checksums)
├── scripts/
│   ├── fetch_models.sh
│   └── calibrate/            # M4: 5/9-point calibration routine
├── configs/
│   └── default.toml
└── testdata/                 # recorded landmark sequences (JSON) for deterministic unit tests
```

## 3. Data contracts (the seams)

```go
// capture
type Frame struct {
    Data      []byte    // RGB24, row-major, no stride padding
    Width     int
    Height    int
    Timestamp time.Time  // monotonic; set at capture, never overwritten downstream
    Seq       uint64     // for drop detection / latency measurement
}
type FrameSource interface { Next(ctx context.Context) (Frame, error) }

// inference
type Point3D struct{ X, Y, Z float64 } // x,y normalized [0,1]; z model-relative
type FaceROI struct{ X, Y, W, H int }  // pixel rect in the source frame (detector output)
type FaceDetector interface { Detect(ctx context.Context, f Frame) ([]FaceROI, error) } // BlazeFace/YuNet ONNX; needed because FaceMesh expects a cropped, near-square, upright face ROI — feeding it a raw full frame yields garbage landmarks
type LandmarkDetector interface { Detect(ctx context.Context, f Frame) ([]Point3D, error) } // takes a frame already cropped to face ROI (crop step lives in the pipeline, between detector and mesh)

// pose
type Pose6DoF struct{ X, Y, Z, Yaw, Pitch, Roll float64 } // Z in CENTIMETERS, angles DEGREES at the wire; radians internally
type HeadPoseEstimator interface { Estimate(landmarks []Point3D) (Pose6DoF, error) }

// gaze (Phase 1: stub returning zero GazeDelta)
type GazeEstimator interface { Estimate(landmarks []Point3D, head Pose6DoF) (GazeDelta, error) }
type GazeDelta struct{ DX, DY float64 } // normalized screen-space offset

// output
type PoseSink interface { Send(ctx context.Context, p Pose6DoF) error }
```

### Unit & sign conventions (enforced once, at the boundary)

- **OpenTrack UDP wire format (verified 2026-12-16 against opentrack/opentrack wiki "UDP Protocol" + issue #747):** 48-byte datagram, 6 little-endian float64, order **X, Y, Z, Yaw, Pitch, Roll**; translation in **centimeters**, angles in **degrees**. (Rev 1 of this plan had Pitch/Yaw swapped and inches — corrected. Sign conventions per axis still unverified → M1 empirical test with `trackir-sender`.)
- Datagram handling rules observed by OpenTrack: short datagrams dropped; NaN/Inf in any field drops the whole datagram → `internal/output` must sanitize (reject non-finite poses rather than send them).
- Internal math: radians. Degrees conversion happens ONLY in `internal/output`.
- Axis inversion: per-axis booleans in `default.toml` (`[axes] invert_x = false ...`), never hardcoded.

## 4. Threading model

```
[capture] --chan(cap=2, drop-oldest)--> [inference] --chan(cap=1)--> [pose+fusion] --chan(cap=1)--> [udp output]
```

- Every hop: bounded channel, **senders never block** — on full, drop oldest. Mechanically guarantees: no UDP bursts, no stale-frame lag.
- **Frame buffer pooling:** `Frame.Data` must NOT allocate per frame. Use a `sync.Pool` / pre-allocated ring of 3–4 RGB24 buffers (1080p RGB24 ≈ 6 MB each; continuous allocation = GC churn). Buffers are recycled after inference completes; a frame is only handed downstream while its buffer is owned by the pipeline stage.
- **Timestamp propagation:** `Frame.Timestamp`/`Seq` are set once at capture and passed through unchanged by inference and pose; `fusion` computes `dt` from *capture* timestamps, never from inference-completion time.
- `fusion` is the only place computing `dt` (clamped to avoid div-by-zero on duplicate timestamps).
- UDP sender coalesces latest-state (drop oldest pose when full); OpenTrack tolerates missed packets.
- Lifecycle: one `context.Context`; signal handling only in `cmd/tracker`. Graceful drain on exit.
- Failure policy: camera disconnect → freeze last-known pose + log, retry capture with backoff; never crash the game session.
- **Control channel (recenter/pause while ATS has focus):** terminal stdin won't work when the game is focused (Wayland/Proton). Decide in M2 among: (a) Unix domain socket + tiny `ats-gaze-trackerctl` CLI triggered by a desktop shortcut (recommended — no extra permissions, works under any compositor), (b) evdev listener on `/dev/input/event*` for a dedicated key (needs `input` group membership), (c) OpenTrack's own bindings where sufficient. Whichever wins must cover both M2 recenter and M3 pause.

## 5. Milestones (with acceptance criteria)

### M0 — Skeleton & observability
Repo init, `go.mod` (Go 1.24), config loading with strict validation (error on missing required keys), `log/slog` with `--verbose` printing per-stage latency + drop counts.
**Accept:** `go test ./...` green; `tracker --config configs/default.toml --verbose` runs and logs stage timings with mock sources.

### M1 — Fake output & plumbing
`internal/output` (TrackIR UDP), `cmd/trackir-sender` sine-sweep generator, mock FrameSource/Pose6DoF generator.
**Accept:** ATS camera responds smoothly to `trackir-sender` via OpenTrack; byte order/units/axis signs documented in PLAN.md after empirical verification. Decide whether translation (X/Y/Z) is used at all or angles-only.

### M2 — Head tracking MVP
Pipeline: `internal/capture` (V4L2 via ioctl/x-sys) → **face detection** (BlazeFace or YuNet ONNX; MediaPipe FaceMesh only accepts a tightly cropped, near-square, upright face ROI — feeding a raw full frame yields garbage landmarks once the head moves) → ROI crop → `internal/inference` (FaceMesh 478 via `yalue/onnxruntime_go` + fetched `libonnxruntime.so`) → `internal/pose` (Kabsch). Fallback ROI strategy if detector misses: track last-known bounding box with margin. Recenter + pause exposed via the control channel (Section 4) — mechanism chosen here. `--dump-landmarks` diagnostic mode builds `testdata/` recordings while capture path is fresh. Model spike: verify ONNX exports + input signatures (FaceMesh expect NCHW float32 192×192 or 256×256 — record actual), record in config.
**Accept:** live head movement drives ATS camera *while moving the head* (no garbage landmarks); recenter + pause work with ATS focused; landmark recordings committed to `testdata/`.

### M3 — Playability & smoothing
`internal/fusion`: One-Euro filter per axis (min_cutoff, beta, d_cutoff from config), weighted head/eye blending, center deadzone + soft response curve, axis inversions, pause toggle.
**Accept:** unit tests on synthetic jitter sequences (known variance in → known variance out, tolerance-asserted); `go test -bench` measures end-to-end capture→UDP latency; **latency target defined and met** (propose <50 ms @ 30 fps — confirm).

### M4 — Phase 2: eye tracking (split)
- **M4a:** iris landmarks (FaceMesh pts 468–477) extracted + recorded to `testdata/` (recording can start in M2).
- **M4b:** calibration routine (5/9-point) → ridge regression (gonum) mapping normalized iris offset → screen-space GazeDelta; wire into fusion. Design calibration UX (terminal-driven vs overlay) BEFORE coding.
**Accept:** calibrated gaze steers camera; regression fit error measured on held-out recordings.

## 6. Risks & open items

1. **cgo/ORT build requirement** — CGO_ENABLED=1 + C toolchain on target; `libonnxruntime.so` fetched by script. Only `internal/inference` imports cgo.
2. **MediaPipe ONNX export availability** — verify in M2 spike; fallback: TFLite face_landmarker.task via a different runtime (would change `internal/inference` only).
3. **Kabsch translation accuracy** — acceptable for M1–M3 (angles matter most); EPnP behind same interface if needed.
4. **OpenTrack protocol details** — order/units now VERIFIED (`X, Y, Z` cm, `Yaw, Pitch, Roll` deg, 48B LE doubles); remaining: per-axis sign conventions and Z-scaling/mouse-zone behavior → verify empirically in M1, document.
5. **V4L2 permissions** — user in `video` group; README note. (evdev control channel, if chosen, needs `input` group.)
6. **Latency budget** — define target number in M0/M1 or M3 success is unfalsifiable.
7. **Face ROI quality under motion/lighting** — detector misses produce garbage landmarks; mitigate with last-box tracking fallback (M2) and recorded failure cases in `testdata/`.
8. **Control channel while game focused** — mechanism undecided (Unix socket CLI recommended); must be settled in M2 before recenter/pause UX exists.

## 7. Testing strategy

- Every interface has a pure-Go fake in tests; no test requires the .so or a camera.
- `testdata/`: golden landmark recordings (seeded RNG for synthetic jitter), deterministic fixtures.
- All magic numbers read from config even in tests (proves the no-silent-defaults rule).
- Benchmarks: pipeline latency, inference throughput, filter responsiveness.

## 8. First implementation steps

1. Switch agents; `git init ats-gaze-tracker`; copy this file to `PLAN.md`.
2. M0 skeleton per acceptance criteria above.
