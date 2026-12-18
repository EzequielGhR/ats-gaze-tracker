// Package config loads and validates the tracker's TOML configuration.
//
// PLAN.md §1 mandates "no silent defaults": every key must be present in the
// config file and the loader errors on any missing one. Presence is enforced
// mechanically with pointer fields (*string, *int, *float64, *bool) so a
// legitimate zero value (false, 0.0) is never confused with an absent key.
package config

import (
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the root of the configuration tree. All required scalars are
// pointers; Load guarantees they are non-nil on success.
type Config struct {
	Capture  CaptureConfig  `toml:"capture"`
	Pipeline PipelineConfig `toml:"pipeline"`
	Latency  LatencyConfig  `toml:"latency"`
	Output   OutputConfig   `toml:"output"`
	Axes     AxesConfig     `toml:"axes"`
}

// CaptureConfig describes the camera capture stage (PLAN.md §2).
type CaptureConfig struct {
	Device *string `toml:"device"`
	Width  *int    `toml:"width"`
	Height *int    `toml:"height"`
	FPS    *int    `toml:"fps"`
}

// PipelineConfig holds the bounded channel capacities between stages
// (PLAN.md §4: drop-oldest queues, sender never blocks).
type PipelineConfig struct {
	CaptureToInference *int `toml:"capture_to_inference"`
	InferenceToPose    *int `toml:"inference_to_pose"`
	PoseToOutput       *int `toml:"pose_to_output"`
}

// LatencyConfig holds the end-to-end latency budget (PLAN.md §6 risk 6).
type LatencyConfig struct {
	BudgetMS *float64 `toml:"budget_ms"`
}

// OutputConfig describes where poses are sent (PLAN.md §3: OpenTrack listens
// for TrackIR-style UDP datagrams; port 4242 is OpenTrack's default).
type OutputConfig struct {
	Host *string `toml:"host"`
	Port *int    `toml:"port"`
}

// AxesConfig holds per-axis sign inversion flags (PLAN.md §3). Inversions are
// config, never hardcoded.
type AxesConfig struct {
	InvertX     *bool `toml:"invert_x"`
	InvertY     *bool `toml:"invert_y"`
	InvertZ     *bool `toml:"invert_z"`
	InvertYaw   *bool `toml:"invert_yaw"`
	InvertPitch *bool `toml:"invert_pitch"`
	InvertRoll  *bool `toml:"invert_roll"`
}

// Load reads the TOML configuration at path and validates it. It returns an
// error if the file cannot be read, contains unknown keys, omits any required
// key, or holds a value failing sanity checks. There are no defaults.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("config: open %s: %w", path, err)
	}
	defer f.Close()

	var cfg Config
	md, err := toml.NewDecoder(f).Decode(&cfg)
	if err != nil {
		return nil, fmt.Errorf("config: decode %s: %w", path, err)
	}
	// Unknown keys are rejected here: BurntSushi/toml tracks which keys of the
	// document mapped onto struct fields; anything left over is a typo.
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		names := make([]string, len(undecoded))
		for i, k := range undecoded {
			names[i] = k.String()
		}
		sort.Strings(names)
		return nil, fmt.Errorf("config: unknown key(s): %s", strings.Join(names, ", "))
	}

	if missing := missingKeys(reflect.ValueOf(&cfg).Elem(), ""); len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("config: missing required key(s): %s", strings.Join(missing, ", "))
	}
	if err := cfg.sanity(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// missingKeys walks v and returns the dotted TOML path of every nil pointer
// field, i.e. every key absent from the decoded file.
func missingKeys(v reflect.Value, path string) []string {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return []string{path}
		}
		return nil
	case reflect.Struct:
		t := v.Type()
		var missing []string
		for i := range t.NumField() {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("toml"), ",")
			// name := strings.Split(t.Field(i).Tag.Get("toml"), ",")[0]
			sub := name
			if path != "" {
				sub = path + "." + name
			}
			missing = append(missing, missingKeys(v.Field(i), sub)...)
		}
		return missing
	}
	return nil
}

// sanity enforces semantic constraints on values that are present.
func (c *Config) sanity() error {
	var problems []string
	check := func(desc string, ok bool) {
		if !ok {
			problems = append(problems, desc)
		}
	}
	check("capture.device must be non-empty", *c.Capture.Device != "")
	check("capture.width must be > 0", *c.Capture.Width > 0)
	check("capture.height must be > 0", *c.Capture.Height > 0)
	check("capture.fps must be > 0", *c.Capture.FPS > 0)
	check("pipeline.capture_to_inference must be >= 1", *c.Pipeline.CaptureToInference >= 1)
	check("pipeline.inference_to_pose must be >= 1", *c.Pipeline.InferenceToPose >= 1)
	check("pipeline.pose_to_output must be >= 1", *c.Pipeline.PoseToOutput >= 1)
	check("latency.budget_ms must be > 0", *c.Latency.BudgetMS > 0)
	check("output.host must be non-empty", *c.Output.Host != "")
	check("output.port must be in 1..65535", *c.Output.Port >= 1 && *c.Output.Port <= 65535)
	if len(problems) > 0 {
		return fmt.Errorf("config: invalid value(s): %s", strings.Join(problems, ", "))
	}
	return nil
}
