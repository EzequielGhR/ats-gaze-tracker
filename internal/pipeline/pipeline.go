package pipeline

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/capture"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/config"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/output"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// Stage names used in stats logging.
const (
	StageCapture   = "capture"
	StageInference = "inference"
	StagePose      = "pose"
	StageOutput    = "output"
)

// stageRecorder tracks per-stage throughput and work latency.
type stageRecorder struct {
	name    string
	n       atomic.Uint64
	totalNS atomic.Int64
	maxNS   atomic.Int64
}

func (r *stageRecorder) observe(d time.Duration) {
	r.n.Add(1)
	r.totalNS.Add(int64(d))
	for {
		cur := r.maxNS.Load()
		if int64(d) <= cur || r.maxNS.CompareAndSwap(cur, int64(d)) {
			return
		}
	}
}

func (r *stageRecorder) snapshot() (n uint64, avg, max time.Duration) {
	n = r.n.Load()
	if n > 0 {
		avg = time.Duration(r.totalNS.Load() / int64(n))
		max = time.Duration(r.maxNS.Load())
	}
	return n, avg, max
}

// Pipeline runs the stage graph from PLAN.md §4:
//
//	[capture] --queue--> [inference] --queue--> [pose] --queue--> [output]
//
// Every hop is a bounded drop-oldest queue (Queue): stage senders never block,
// so the pipeline cannot accumulate stale-frame lag or UDP bursts. On context
// cancellation the capture stage stops, each queue drains, and Run returns.
type Pipeline struct {
	logger *slog.Logger

	src       capture.FrameSource
	detector  inference.LandmarkDetector
	estimator pose.HeadPoseEstimator
	sink      output.PoseSink
	framesQ   *Queue[capture.Frame]
	pointsQ   *Queue[[]inference.Point3D]
	posesQ    *Queue[pose.Pose6DoF]
	recs      [4]*stageRecorder
}

// New builds a Pipeline from config capacities and the stage implementations.
func New(logger *slog.Logger, cfg *config.Config, src capture.FrameSource, det inference.LandmarkDetector, est pose.HeadPoseEstimator, sink output.PoseSink) *Pipeline {
	return &Pipeline{
		logger:    logger,
		src:       src,
		detector:  det,
		estimator: est,
		sink:      sink,
		framesQ:   NewQueue[capture.Frame](*cfg.Pipeline.CaptureToInference),
		pointsQ:   NewQueue[[]inference.Point3D](*cfg.Pipeline.InferenceToPose),
		posesQ:    NewQueue[pose.Pose6DoF](*cfg.Pipeline.PoseToOutput),
		recs: [4]*stageRecorder{
			{name: StageCapture},
			{name: StageInference},
			{name: StagePose},
			{name: StageOutput},
		},
	}
}

// Run drives all stages until ctx is done, then drains and returns. Capture
// errors are logged and retried with backoff (PLAN.md §4 failure policy); the
// pipeline never crashes on a failing stage.
func (p *Pipeline) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); p.captureLoop(ctx) }()
	go func() { defer wg.Done(); p.inferenceLoop(ctx) }()
	go func() { defer wg.Done(); p.poseLoop(ctx) }()
	go func() { defer wg.Done(); p.outputLoop(ctx) }()

	statsDone := make(chan struct{})
	go func() { defer close(statsDone); p.reportStats(ctx) }()

	wg.Wait()
	// ctx is done by now (the only way the stage loops exit); the reporter
	// logs its final line and shuts down.
	<-statsDone
	return nil
}

func (p *Pipeline) captureLoop(ctx context.Context) {
	defer p.framesQ.Close()
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		start := time.Now()
		f, err := p.src.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return // graceful shutdown
			}
			p.logger.Error("capture error; retrying", "err", err, "backoff", backoff)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
			if backoff < 2*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = 100 * time.Millisecond
		p.recs[0].observe(time.Since(start))
		p.framesQ.Push(f)
	}
}

func (p *Pipeline) inferenceLoop(ctx context.Context) {
	defer p.pointsQ.Close()
	for {
		f, err := p.framesQ.Pop(ctx)
		if err != nil {
			return // ErrQueueClosed or ctx done; queue already drained
		}
		start := time.Now()
		pts, err := p.detector.Detect(ctx, f)
		if err != nil {
			p.logger.Error("inference error; dropping frame", "err", err, "seq", f.Seq)
			continue
		}
		p.recs[1].observe(time.Since(start))
		p.pointsQ.Push(pts)
	}
}

func (p *Pipeline) poseLoop(ctx context.Context) {
	defer p.posesQ.Close()
	for {
		pts, err := p.pointsQ.Pop(ctx)
		if err != nil {
			return
		}
		start := time.Now()
		ps, err := p.estimator.Estimate(pts)
		if err != nil {
			p.logger.Error("pose error; dropping frame", "err", err)
			continue
		}
		p.recs[2].observe(time.Since(start))
		p.posesQ.Push(ps)
	}
}

func (p *Pipeline) outputLoop(ctx context.Context) {
	for {
		ps, err := p.posesQ.Pop(ctx)
		if err != nil {
			return
		}
		start := time.Now()
		if err := p.sink.Send(ctx, ps); err != nil {
			p.logger.Error("output error", "err", err)
			continue
		}
		p.recs[3].observe(time.Since(start))
	}
}

// reportStats logs per-stage throughput, latency and queue drops once per
// second, plus a final line on shutdown.
func (p *Pipeline) reportStats(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			p.logStats()
		case <-ctx.Done():
			p.logStats()
			return
		}
	}
}

func (p *Pipeline) logStats() {
	drops := p.Drops()
	for i, rec := range p.recs {
		n, avg, max := rec.snapshot()
		p.logger.Debug("stage stats",
			"stage", rec.name, "n", n,
			"avg", avg.String(), "max", max.String(),
			"drops", drops[i])
	}
}

// Drops reports items discarded by each stage's input queue, in stage order
// (capture, inference, pose, output). The capture stage has no input queue,
// so its count is always 0.
func (p *Pipeline) Drops() [4]uint64 {
	return [4]uint64{0, p.framesQ.Drops(), p.pointsQ.Drops(), p.posesQ.Drops()}
}
