package inference_test

import (
	"context"
	"testing"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/capture"
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
)

// Compile-time proof that the seams are satisfiable by pure-Go fakes (PLAN.md
// §7): no test in this repo may require a camera or libonnxruntime.so.
type fakeFaceDetector struct{ rois []inference.FaceROI }

func (f fakeFaceDetector) Detect(context.Context, capture.Frame) ([]inference.FaceROI, error) {
	return f.rois, nil
}

type fakeLandmarkDetector struct{ pts []inference.Point3D }

func (f fakeLandmarkDetector) Detect(context.Context, capture.Frame) ([]inference.Point3D, error) {
	return f.pts, nil
}

var (
	_ inference.FaceDetector     = fakeFaceDetector{}
	_ inference.LandmarkDetector = fakeLandmarkDetector{}
)

func TestFakeDetectors(t *testing.T) {
	fd := fakeFaceDetector{rois: []inference.FaceROI{{X: 1, Y: 2, W: 3, H: 4}}}
	rois, err := fd.Detect(context.Background(), capture.Frame{})
	if err != nil || len(rois) != 1 || rois[0] != (inference.FaceROI{X: 1, Y: 2, W: 3, H: 4}) {
		t.Errorf("FaceDetector fake: rois=%v err=%v", rois, err)
	}
	ld := fakeLandmarkDetector{pts: []inference.Point3D{{X: 0.5, Y: 0.5, Z: 0}}}
	pts, err := ld.Detect(context.Background(), capture.Frame{})
	if err != nil || len(pts) != 1 {
		t.Errorf("LandmarkDetector fake: pts=%v err=%v", pts, err)
	}
}
