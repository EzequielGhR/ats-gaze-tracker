// Package pose defines the head-pose seam (PLAN.md §3). The first
// implementation is Kabsch/orthographic Procrustes (M2); a full PnP (EPnP)
// upgrade can slot in behind the same HeadPoseEstimator interface (PLAN.md §1).
package pose

import (
	"github.com/EzequielGhR/ats-gaze-tracker/internal/inference"
)

// Pose6DoF is a head pose.
//
// Units (PLAN.md §3): Yaw, Pitch and Roll are RADIANS internally; the OpenTrack
// wire format wants degrees and centimeters, and that conversion happens ONLY
// in internal/output. Do not convert units anywhere else.
type Pose6DoF struct{ X, Y, Z, Yaw, Pitch, Roll float64 }

// HeadPoseEstimator maps FaceMesh landmarks to a head pose.
type HeadPoseEstimator interface {
	Estimate(landmarks []inference.Point3D) (Pose6DoF, error)
}
