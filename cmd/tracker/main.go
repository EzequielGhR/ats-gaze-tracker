// Command tracker is the entrypoint for the head-movement tracker (PLAN.md
// §2). It owns CLI flags, config loading, logging setup and signal handling;
// all pipeline behaviour lives behind the internal/* seams.
//
// M1 wires the real TrackIR UDP output stage; capture/inference/pose remain
// mocks until M2.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/config"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/output"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pipeline"
)

func main() {
	configPath := flag.String("config", "", "path to TOML config file (required)")
	verbose := flag.Bool("verbose", false, "log per-stage latency and drop counts")
	flag.Parse()

	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "tracker: --config is required")
		flag.Usage()
		os.Exit(2)
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tracker:", err)
		os.Exit(1)
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	logger.Info("starting",
		"config", *configPath,
		"device", *cfg.Capture.Device,
		"resolution", fmt.Sprintf("%dx%d", *cfg.Capture.Width, *cfg.Capture.Height),
		"fps", *cfg.Capture.FPS,
		"output_addr", fmt.Sprintf("%s:%d", *cfg.Output.Host, *cfg.Output.Port),
		"latency_budget_ms", *cfg.Latency.BudgetMS)
	logger.Warn("M1: capture/inference/pose are mocks; output sends real TrackIR UDP poses (real capture + ONNX land in M2)")

	// Signal handling lives here and only here (PLAN.md §4).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	src := pipeline.NewMockFrameSource(*cfg.Capture.Width, *cfg.Capture.Height, *cfg.Capture.FPS, 0)
	defer src.Close()
	// Axis inversions are config, never hardcoded (PLAN.md §3); the rad→deg
	// wire conversion itself lives behind output.PoseSink.
	inv := output.AxisInversion{
		X:     *cfg.Axes.InvertX,
		Y:     *cfg.Axes.InvertY,
		Z:     *cfg.Axes.InvertZ,
		Yaw:   *cfg.Axes.InvertYaw,
		Pitch: *cfg.Axes.InvertPitch,
		Roll:  *cfg.Axes.InvertRoll,
	}
	sender, err := output.NewTrackIRSender(*cfg.Output.Host, *cfg.Output.Port, inv)
	if err != nil {
		logger.Error("output setup failed", "err", err)
		os.Exit(1)
	}
	defer sender.Close()

	p := pipeline.New(logger, cfg, src,
		pipeline.NewMockLandmarkDetector(478),
		pipeline.MockHeadPoseEstimator{},
		sender)

	if err := p.Run(ctx); err != nil {
		logger.Error("pipeline failed", "err", err)
		os.Exit(1)
	}

	drops := p.Drops()
	logger.Info("shutdown complete",
		"poses_sent", sender.Sent(),
		"drops_capture", drops[0],
		"drops_inference", drops[1],
		"drops_pose", drops[2],
		"drops_output", drops[3])
}
