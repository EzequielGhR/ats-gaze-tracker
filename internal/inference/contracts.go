// Package inference defines the detector seams (PLAN.md §3). The real ONNX
// Runtime implementations land in M2 and are the ONLY place cgo lives; these
// interfaces and their pure-Go fakes keep the rest of the pipeline testable
// without a camera or libonnxruntime.so (PLAN.md §7).
package inference

import (
	"context"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/capture"
)

// Point3D is one landmark. X and Y are normalized to [0,1]; Z is
// model-relative (its scale depends on the model export, recorded in config —
// PLAN.md §1).
type Point3D struct{ X, Y, Z float64 }

// FaceROI is a pixel rectangle in the source frame, as produced by a
// FaceDetector. MediaPipe FaceMesh only accepts a tightly cropped, near-square,
// upright face ROI — feeding it a raw full frame yields garbage landmarks once
// the head moves (PLAN.md §5 M2).
type FaceROI struct{ X, Y, W, H int }

// FaceDetector finds face regions in a frame (BlazeFace/YuNet ONNX, M2).
type FaceDetector interface {
	Detect(ctx context.Context, f capture.Frame) ([]FaceROI, error)
}

// LandmarkDetector extracts FaceMesh landmarks (478 points, M2) from a frame
// already cropped to a face ROI; the crop step lives in the pipeline, between
// detector and mesh (PLAN.md §3).
type LandmarkDetector interface {
	Detect(ctx context.Context, f capture.Frame) ([]Point3D, error)
}
