// Command tracker is the entrypoint for the head-movement tracker (PLAN.md
// §2). It owns CLI flags, config loading, logging setup and signal handling;
// all pipeline behaviour lives behind the internal/* seams.
//
// M0 wires the mock capture/inference/pose stages and a logging sink so the
// pipeline shape, stage timing and drop counting can be exercised without
// hardware. Real V4L2 capture and ONNX inference replace the mocks in M2.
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
		"latency_budget_ms", *cfg.Latency.BudgetMS)
	logger.Warn("M0 skeleton: capture/inference/pose are mocks; output only logs poses (real capture + ONNX land in M2)")

	// Signal handling lives here and only here (PLAN.md §4).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	src := pipeline.NewMockFrameSource(*cfg.Capture.Width, *cfg.Capture.Height, *cfg.Capture.FPS, 0)
	defer src.Close()
	sink := pipeline.NewLoggingSink(logger)

	p := pipeline.New(logger, cfg, src,
		pipeline.NewMockLandmarkDetector(478),
		pipeline.MockHeadPoseEstimator{},
		sink)

	if err := p.Run(ctx); err != nil {
		logger.Error("pipeline failed", "err", err)
		os.Exit(1)
	}

	drops := p.Drops()
	logger.Info("shutdown complete",
		"poses_sent", sink.Sent(),
		"drops_capture", drops[0],
		"drops_inference", drops[1],
		"drops_pose", drops[2],
		"drops_output", drops[3])
}
