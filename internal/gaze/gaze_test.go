package gaze_test

import (
	"testing"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/gaze"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

var _ gaze.GazeEstimator = gaze.NoOp{}

func TestNoOpGaze(t *testing.T) {
	var est gaze.GazeEstimator = gaze.NoOp{}
	d, err := est.Estimate([]inference.Point3D{{X: 0.5, Y: 0.5}}, pose.Pose6DoF{})
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if d != (gaze.GazeDelta{}) {
		t.Errorf("NoOp returned %+v, want zero GazeDelta", d)
	}
}
