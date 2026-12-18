package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EzequielGhR/ats-gaze-tracker/internal/config"
)

// validTOML is a complete, valid configuration: every required key present.
const validTOML = `[capture]
device = "/dev/video0"
width = 1280
height = 720
fps = 30

[pipeline]
capture_to_inference = 2
inference_to_pose = 1
pose_to_output = 1

[latency]
budget_ms = 50.0

[output]
host = "127.0.0.1"
port = 4242

[axes]
invert_x = false
invert_y = false
invert_z = false
invert_yaw = false
invert_pitch = false
invert_roll = false
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadValid(t *testing.T) {
	cfg, err := config.Load(writeConfig(t, validTOML))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := *cfg.Capture.Device; got != "/dev/video0" {
		t.Errorf("device = %q", got)
	}
	if *cfg.Capture.Width != 1280 || *cfg.Capture.Height != 720 || *cfg.Capture.FPS != 30 {
		t.Errorf("capture dims/fps = %d x %d @ %d", *cfg.Capture.Width, *cfg.Capture.Height, *cfg.Capture.FPS)
	}
	if *cfg.Pipeline.CaptureToInference != 2 || *cfg.Pipeline.InferenceToPose != 1 || *cfg.Pipeline.PoseToOutput != 1 {
		t.Errorf("pipeline caps = %+v", cfg.Pipeline)
	}
	if *cfg.Latency.BudgetMS != 50.0 {
		t.Errorf("budget_ms = %v", *cfg.Latency.BudgetMS)
	}
	if *cfg.Output.Host != "127.0.0.1" || *cfg.Output.Port != 4242 {
		t.Errorf("output host/port = %q/%d", *cfg.Output.Host, *cfg.Output.Port)
	}
	// Present-but-zero values (false) must pass, not be rejected as missing.
	for name, v := range map[string]*bool{
		"invert_x":     cfg.Axes.InvertX,
		"invert_y":     cfg.Axes.InvertY,
		"invert_z":     cfg.Axes.InvertZ,
		"invert_yaw":   cfg.Axes.InvertYaw,
		"invert_pitch": cfg.Axes.InvertPitch,
		"invert_roll":  cfg.Axes.InvertRoll,
	} {
		if v == nil {
			t.Errorf("%s is nil after successful load", name)
		} else if *v {
			t.Errorf("%s = true, want false", name)
		}
	}
}

func TestLoadMissingRequiredKey(t *testing.T) {
	// Every required key line in validTOML; removing it must fail with an
	// error naming the dotted key path.
	lines := []string{
		`device = "/dev/video0"`,
		`width = 1280`,
		`height = 720`,
		`fps = 30`,
		`capture_to_inference = 2`,
		`inference_to_pose = 1`,
		`pose_to_output = 1`,
		`budget_ms = 50.0`,
		`host = "127.0.0.1"`,
		`port = 4242`,
		`invert_x = false`,
		`invert_y = false`,
		`invert_z = false`,
		`invert_yaw = false`,
		`invert_pitch = false`,
		`invert_roll = false`,
	}
	wantKeys := []string{
		"capture.device",
		"capture.width",
		"capture.height",
		"capture.fps",
		"pipeline.capture_to_inference",
		"pipeline.inference_to_pose",
		"pipeline.pose_to_output",
		"latency.budget_ms",
		"output.host",
		"output.port",
		"axes.invert_x",
		"axes.invert_y",
		"axes.invert_z",
		"axes.invert_yaw",
		"axes.invert_pitch",
		"axes.invert_roll",
	}
	for i, line := range lines {
		if !strings.Contains(validTOML, line+"\n") {
			t.Fatalf("validTOML fixture drifted: line %q not found", line)
		}
		content := strings.Replace(validTOML, line+"\n", "", 1)
		_, err := config.Load(writeConfig(t, content))
		if err == nil {
			t.Fatalf("removing %q: Load succeeded, want error", line)
		}
		if !strings.Contains(err.Error(), wantKeys[i]) {
			t.Errorf("removing %q: error %q does not mention %q", line, err, wantKeys[i])
		}
	}
}

func TestLoadMissingSection(t *testing.T) {
	// Drop the whole trailing [axes] section (header + keys).
	content := validTOML[:strings.Index(validTOML, "[axes]")]
	_, err := config.Load(writeConfig(t, content))
	if err == nil {
		t.Fatal("removing [axes]: Load succeeded, want error")
	}
	for _, key := range []string{"axes.invert_x", "axes.invert_roll"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("error %q does not mention %q", err, key)
		}
	}
}

func TestLoadRejectsUnknownKey(t *testing.T) {
	content := strings.Replace(validTOML, "[capture]\n", "[capture]\nbogus = 1\n", 1)
	if _, err := config.Load(writeConfig(t, content)); err == nil {
		t.Fatal("unknown key accepted, want error")
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	content := validTOML
	for _, bad := range [][2]string{
		{`width = 1280`, `width = 0`},
		{`height = 720`, `height = -1`},
		{`fps = 30`, `fps = 0`},
		{`pose_to_output = 1`, `pose_to_output = 0`},
		{`budget_ms = 50.0`, `budget_ms = 0.0`},
		{`device = "/dev/video0"`, `device = ""`},
		{`host = "127.0.0.1"`, `host = ""`},
		{`port = 4242`, `port = 0`},
		{`port = 4242`, `port = 65536`},
	} {
		mutated := strings.Replace(content, bad[0], bad[1], 1)
		if _, err := config.Load(writeConfig(t, mutated)); err == nil {
			t.Errorf("%s accepted, want error", bad[1])
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := config.Load(filepath.Join(t.TempDir(), "nope.toml")); err == nil {
		t.Fatal("missing file accepted, want error")
	}
}

func TestLoadMalformedTOML(t *testing.T) {
	if _, err := config.Load(writeConfig(t, "this is not toml [[[")); err == nil {
		t.Fatal("malformed TOML accepted, want error")
	}
}
