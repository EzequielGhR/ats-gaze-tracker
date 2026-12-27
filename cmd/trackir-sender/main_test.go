package main

import (
	"math"
	"testing"
)

const eps = 1e-9

func TestSweepPoseAtZero(t *testing.T) {
	// sin(0) = 0: the sweep starts at the origin on every axis.
	params := sweepParams{hz: 1, amplitudeRad: math.Pi / 2}
	p := params.pose(0)
	if p.X != 0 || p.Y != 0 || p.Z != 0 || p.Yaw != 0 || p.Pitch != 0 || p.Roll != 0 {
		t.Errorf("pose(0) = %+v, want all zeros", p)
	}
}

func TestSweepPosePeaks(t *testing.T) {
	// Yaw sweeps at hz, pitch at hz/2, roll at hz/4: each reaches +amplitude
	// a quarter period after its own frequency's period starts.
	hz := 2.0
	amp := math.Pi / 3 // 60°
	params := sweepParams{hz: hz, amplitudeRad: amp}
	peaks := []struct {
		name string
		t    float64
		want float64
	}{
		{"yaw", 1 / (4 * hz), amp},
		{"pitch", 1 / (2 * hz), amp},
		{"roll", 1 / hz, amp},
	}
	for _, pk := range peaks {
		p := params.pose(pk.t)
		var got float64
		switch pk.name {
		case "yaw":
			got = p.Yaw
		case "pitch":
			got = p.Pitch
		case "roll":
			got = p.Roll
		}
		if math.Abs(got-pk.want) > eps {
			t.Errorf("%s peak at t=%v = %v, want %v", pk.name, pk.t, got, pk.want)
		}
	}
}

func TestSweepPoseCommonPeriod(t *testing.T) {
	// The three frequencies (hz, hz/2, hz/4) share the period 4/hz.
	hz := 1.5
	params := sweepParams{hz: hz, amplitudeRad: 1}
	for _, tt := range []float64{0.1, 0.7, 2.3} {
		a, b := params.pose(tt), params.pose(tt+4/hz)
		if math.Abs(a.Yaw-b.Yaw) > eps || math.Abs(a.Pitch-b.Pitch) > eps || math.Abs(a.Roll-b.Roll) > eps {
			t.Errorf("pose(%v) != pose(%v+%v): %+v vs %+v", tt, tt, 4/hz, a, b)
		}
	}
}

func TestSweepPoseTranslate(t *testing.T) {
	hz := 1.0
	cm := 25.0
	// Translation off: X/Y/Z stay zero (M1 default is angles-only).
	off := sweepParams{hz: hz, amplitudeRad: 1}
	for _, tt := range []float64{0, 0.3, 1.1} {
		if p := off.pose(tt); p.X != 0 || p.Y != 0 || p.Z != 0 {
			t.Fatalf("translate=false: pose(%v) = %+v, want zero translation", tt, p)
		}
	}
	// Translation on: each translation axis peaks at +amplitude a quarter
	// period after its own frequency starts (same hz, hz/2, hz/4 pattern).
	on := sweepParams{hz: hz, amplitudeRad: 1, translate: true, translateCM: cm}
	peaks := []struct {
		name string
		t    float64
		got  float64
	}{
		{"X", 1 / (4 * hz), on.pose(1 / (4 * hz)).X},
		{"Y", 1 / (2 * hz), on.pose(1 / (2 * hz)).Y},
		{"Z", 1 / hz, on.pose(1 / hz).Z},
	}
	for _, pk := range peaks {
		if math.Abs(pk.got-cm) > eps {
			t.Errorf("translation %s peak at t=%v = %v, want %v cm", pk.name, pk.t, pk.got, cm)
		}
	}
	for _, tt := range []float64{0.2, 0.9, 3.7} {
		q := on.pose(tt)
		for name, v := range map[string]float64{"X": q.X, "Y": q.Y, "Z": q.Z} {
			if math.Abs(v) > cm+eps {
				t.Errorf("translation %s at t=%v = %v exceeds %v cm", name, tt, v, cm)
			}
		}
	}
}
