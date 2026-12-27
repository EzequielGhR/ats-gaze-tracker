// Command trackir-sender is the M1 verification toy (PLAN.md §5 M1): it emits
// sine-sweep poses over UDP to OpenTrack so the TrackIR wire format — byte
// order, units and per-axis sign conventions — can be confirmed empirically
// before real head tracking lands in M2.
//
// It sends raw, un-inverted poses (no [axes] inversion applied): the point of
// the exercise is to observe exactly what reaches the wire. Angles-only by
// default; --translate additionally sweeps X/Y/Z translation in centimeters
// so cm units and Z behavior can be verified too (PLAN.md §6 risk 4).
//
// The sweep shape is deliberately lopsided — yaw at hz, pitch at hz/2, roll
// at hz/4 — so the three axes are visually distinguishable while watching
// OpenTrack/ATS.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/config"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/output"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// sweepParams describes the sine-sweep pose generator. Angles are radians
// (pose.Pose6DoF convention); the rad→deg wire conversion happens in
// internal/output, never here.
type sweepParams struct {
	hz           float64 // base frequency: yaw at hz, pitch at hz/2, roll at hz/4
	amplitudeRad float64 // angle sweep amplitude, radians
	translate    bool    // also sweep X/Y/Z
	translateCM  float64 // translation sweep amplitude, centimeters
}

// pose returns the pose to send t seconds into the sweep.
func (s sweepParams) pose(t float64) pose.Pose6DoF {
	p := pose.Pose6DoF{
		Yaw:   s.amplitudeRad * math.Sin(2*math.Pi*s.hz*t),
		Pitch: s.amplitudeRad * math.Sin(2*math.Pi*(s.hz/2)*t),
		Roll:  s.amplitudeRad * math.Sin(2*math.Pi*(s.hz/4)*t),
	}
	if s.translate {
		p.X = s.translateCM * math.Sin(2*math.Pi*s.hz*t)
		p.Y = s.translateCM * math.Sin(2*math.Pi*(s.hz/2)*t)
		p.Z = s.translateCM * math.Sin(2*math.Pi*(s.hz/4)*t)
	}
	return p
}

func main() {
	configPath := flag.String("config", "", "path to TOML config file (required; provides [output] host/port)")
	hz := flag.Float64("hz", 0.5, "base sweep frequency in Hz (yaw at hz, pitch at hz/2, roll at hz/4)")
	amplitude := flag.Float64("amplitude", 30, "angle sweep amplitude in degrees")
	duration := flag.Float64("duration", 0, "total sweep time in seconds (0 = until interrupted)")
	fps := flag.Int("fps", 30, "poses per second")
	translate := flag.Bool("translate", false, "additionally sweep X/Y/Z translation in cm")
	translateCM := flag.Float64("translate-cm", 10, "translation sweep amplitude in centimeters")
	flag.Parse()

	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "trackir-sender: --config is required")
		flag.Usage()
		os.Exit(2)
	}

	var problems []string
	check := func(desc string, ok bool) {
		if !ok {
			problems = append(problems, desc)
		}
	}
	check("hz must be > 0", *hz > 0)
	check("amplitude must be >= 0", *amplitude >= 0)
	check("duration must be >= 0", *duration >= 0)
	check("fps must be > 0", *fps > 0)
	check("translate-cm must be >= 0", *translateCM >= 0)
	if len(problems) > 0 {
		fmt.Fprintf(os.Stderr, "trackir-sender: invalid flag value(s): %v\n", problems)
		os.Exit(2)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "trackir-sender:", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// Raw wire observation: no axis inversions, whatever [axes] says.
	sender, err := output.NewTrackIRSender(*cfg.Output.Host, *cfg.Output.Port, output.AxisInversion{})
	if err != nil {
		logger.Error("sender setup failed", "err", err)
		os.Exit(1)
	}
	defer sender.Close()

	logger.Info("sending",
		"addr", fmt.Sprintf("%s:%d", *cfg.Output.Host, *cfg.Output.Port),
		"hz", *hz,
		"amplitude_deg", *amplitude,
		"fps", *fps,
		"duration_s", *duration,
		"translate", *translate,
		"translate_cm", *translateCM)

	// Signal handling lives here and only here (PLAN.md §4).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*duration*float64(time.Second)))
		defer cancel()
	}

	params := sweepParams{
		hz:           *hz,
		amplitudeRad: *amplitude * math.Pi / 180,
		translate:    *translate,
		translateCM:  *translateCM,
	}
	if err := run(ctx, sender, params, *fps, logger); err != nil {
		logger.Error("sweep failed", "err", err)
		os.Exit(1)
	}
	logger.Info("sweep complete", "sent", sender.Sent())
}

// run sends sweep poses at fps until ctx is done. Send errors are logged and
// the sweep continues (same failure policy as the pipeline, PLAN.md §4).
func run(ctx context.Context, sender *output.TrackIRSender, params sweepParams, fps int, logger *slog.Logger) error {
	t0 := time.Now()
	ticker := time.NewTicker(time.Second / time.Duration(fps))
	defer ticker.Stop()
	var errs uint64
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := sender.Send(ctx, params.pose(time.Since(t0).Seconds())); err != nil {
				errs++
				logger.Error("send failed", "err", err)
				continue
			}
			if n := sender.Sent(); n%uint64(fps) == 0 {
				logger.Debug("sweeping", "sent", n, "errors", errs)
			}
		}
	}
}
