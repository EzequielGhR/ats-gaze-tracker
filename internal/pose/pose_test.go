package pose_test

import (
	"testing"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/pose"
)

// fakeEstimator is the pure-Go HeadPoseEstimator fake used across tests.
type fakeEstimator struct {
	out pose.Pose6DoF
	err error
}

func (f fakeEstimator) Estimate([]inference.Point3D) (pose.Pose6DoF, error) {
	return f.out, f.err
}

var _ pose.HeadPoseEstimator = fakeEstimator{}

func TestFakeEstimator(t *testing.T) {
	want := pose.Pose6DoF{X: 1, Y: 2, Z: 3, Yaw: 0.1, Pitch: 0.2, Roll: 0.3}
	var est pose.HeadPoseEstimator = fakeEstimator{out: want}
	got, err := est.Estimate(nil)
	if err != nil {
		t.Fatalf("Estimate: %v", err)
	}
	if got != want {
		t.Errorf("Estimate = %+v, want %+v", got, want)
	}
}
