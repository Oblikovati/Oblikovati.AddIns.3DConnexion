// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"fmt"
	"math"
	"strconv"

	"oblikovati.org/spacemouse/navigate"
)

const (
	minSpeedScale = 0.1
	maxSpeedScale = 5.0
	speedStep     = 0.1

	minDeadzone  = 0.0
	maxDeadzone  = 0.5
	deadzoneStep = 0.01

	presetMatchTol = 1e-6
)

// sensitivityPresets scale the overall speed for the ribbon quick-cycle button.
var sensitivityPresets = []struct {
	name  string
	scale float64
}{
	{name: "Low", scale: 0.5},
	{name: "Medium", scale: 1.0},
	{name: "High", scale: 2.0},
}

const defaultSensitivity = 1 // index of "Medium" (1.0x)

// Tuning holds user-adjustable 6-DOF speed multipliers, deadzone, and axis filters
// layered over [navigate.DefaultConfig].
type Tuning struct {
	OverallScale float64
	PanScale     float64
	ZoomScale    float64
	OrbitScale   float64
	Deadzone     float64
	DominantAxis bool
	InvertZoom   bool
}

// DefaultTuning returns the baseline 1.0x multipliers matching [navigate.DefaultConfig].
//
//	tuning := bridge.DefaultTuning()
func DefaultTuning() Tuning {
	base := navigate.DefaultConfig()
	return Tuning{
		OverallScale: 1.0,
		PanScale:     1.0,
		ZoomScale:    1.0,
		OrbitScale:   1.0,
		Deadzone:     base.Deadzone,
		DominantAxis: base.DominantAxis,
		InvertZoom:   base.InvertZoom,
	}
}

// Config converts the user tuning multipliers and flags into a [navigate.Config].
//
//	cfg := bridge.DefaultTuning().Config()
func (t Tuning) Config() navigate.Config {
	cfg := navigate.DefaultConfig()
	cfg.PanSpeed *= t.OverallScale * t.PanScale
	cfg.ZoomSpeed *= t.OverallScale * t.ZoomScale
	cfg.OrbitSpeed *= t.OverallScale * t.OrbitScale
	cfg.RollSpeed *= t.OverallScale * t.OrbitScale
	cfg.Deadzone = t.Deadzone
	cfg.DominantAxis = t.DominantAxis
	cfg.InvertZoom = t.InvertZoom
	return cfg
}

func (t Tuning) sensitivityLabel() string {
	if idx, ok := presetIndexForScale(t.OverallScale); ok {
		return "Sensitivity: " + sensitivityPresets[idx].name
	}
	return "Sensitivity: " + formatMetric(t.OverallScale) + "x"
}

func presetIndexForScale(scale float64) (int, bool) {
	for i, p := range sensitivityPresets {
		if math.Abs(scale-p.scale) <= presetMatchTol {
			return i, true
		}
	}
	return 0, false
}

func (t *Tuning) applyControl(controlID, raw string) error {
	switch controlID {
	case ControlOverallSpeed, ControlPanSpeed, ControlZoomSpeed, ControlOrbitSpeed:
		return t.applySpeedControl(controlID, raw)
	case ControlDeadzone:
		val, err := parseBoundedFloat(controlID, raw, minDeadzone, maxDeadzone)
		if err == nil {
			t.Deadzone = val
		}
		return err
	case ControlDominantAxis, ControlInvertZoom:
		return t.applyFlagControl(controlID, raw)
	default:
		return fmt.Errorf("spacemouse: unknown settings control %q (expected one of %s..%s)",
			controlID, ControlOverallSpeed, ControlInvertZoom)
	}
}

func (t *Tuning) applySpeedControl(controlID, raw string) error {
	val, err := parseBoundedFloat(controlID, raw, minSpeedScale, maxSpeedScale)
	if err != nil {
		return err
	}
	switch controlID {
	case ControlOverallSpeed:
		t.OverallScale = val
	case ControlPanSpeed:
		t.PanScale = val
	case ControlZoomSpeed:
		t.ZoomScale = val
	case ControlOrbitSpeed:
		t.OrbitScale = val
	}
	return nil
}

func (t *Tuning) applyFlagControl(controlID, raw string) error {
	flag, err := strconv.ParseBool(raw)
	if err != nil {
		return fmt.Errorf("spacemouse: control %q value %q must be boolean (\"true\" or \"false\")",
			controlID, raw)
	}
	if controlID == ControlDominantAxis {
		t.DominantAxis = flag
		return nil
	}
	t.InvertZoom = flag
	return nil
}

func parseBoundedFloat(controlID, raw string, minVal, maxVal float64) (float64, error) {
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("spacemouse: control %q value %q must be a finite number in [%g, %g]",
			controlID, raw, minVal, maxVal)
	}
	if val < minVal || val > maxVal {
		return 0, fmt.Errorf("spacemouse: control %q value %g is outside [%g, %g]",
			controlID, val, minVal, maxVal)
	}
	return val, nil
}

func formatMetric(v float64) string {
	rounded := math.Round(v*1000) / 1000
	return strconv.FormatFloat(rounded, 'f', -1, 64)
}
