// Package gaze defines the eye-gaze seam (PLAN.md §3). Phase 1 ships only the
// NoOp stub; Phase 2 (M4) adds ridge-regression calibration behind the same
// GazeEstimator interface.
package gaze

import (
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// GazeDelta is a normalized screen-space offset.
type GazeDelta struct{ DX, DY float64 }

// GazeEstimator maps landmarks plus head pose to a gaze offset.
type GazeEstimator interface {
	Estimate(landmarks []inference.Point3D, head pose.Pose6DoF) (GazeDelta, error)
}

// NoOp is the Phase 1 GazeEstimator stub: it always returns the zero
// GazeDelta, keeping the pipeline shape stable until M4 lands real eye
// tracking.
type NoOp struct{}

// Estimate implements GazeEstimator, returning the zero GazeDelta.
func (NoOp) Estimate([]inference.Point3D, pose.Pose6DoF) (GazeDelta, error) {
	return GazeDelta{}, nil
}
