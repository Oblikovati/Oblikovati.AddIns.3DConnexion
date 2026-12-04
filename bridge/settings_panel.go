// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"log/slog"
	"strconv"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// SettingsPanelID and control IDs for the on-demand 6-DOF Settings task panel.
const (
	SettingsPanelID     = "SpaceMouse.SettingsPanel"
	ControlOverallSpeed = "overall"
	ControlPanSpeed     = "pan"
	ControlZoomSpeed    = "zoom"
	ControlOrbitSpeed   = "orbit"
	ControlDeadzone     = "deadzone"
	ControlDominantAxis = "dominantAxis"
	ControlInvertZoom   = "invertZoom"

	settingsPanelWidthPx = 280
)

func (e *Engine) toggleSettingsPanel() {
	e.mu.Lock()
	if e.panelOpen {
		e.panelOpen = false
		e.invalidCtrl, e.invalidMsg = "", ""
		e.mu.Unlock()
		_, _ = e.api.TaskPanels().Close(SettingsPanelID)
		_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SettingsCommandID, Active: false})
		return
	}
	e.panelOpen = true
	e.savedTuning = e.tuning
	e.invalidCtrl, e.invalidMsg = "", ""
	spec := buildSettingsPanelSpec(e.tuning, "", "")
	e.mu.Unlock()
	_, _ = e.api.TaskPanels().Show(spec)
	_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SettingsCommandID, Active: true})
}

func (e *Engine) handlePanelValueChanged(ev []byte) {
	var ch wire.PanelValueChangedEvent
	if json.Unmarshal(ev, &ch) != nil || ch.WindowId != SettingsPanelID {
		return
	}
	e.applyPanelEdit(ch.ControlId, ch.Value)
}

func (e *Engine) applyPanelEdit(controlID, rawValue string) {
	e.mu.Lock()
	err := e.tuning.applyControl(controlID, rawValue)
	if err != nil {
		e.invalidCtrl, e.invalidMsg = controlID, err.Error()
		spec := buildSettingsPanelSpec(e.tuning, e.invalidCtrl, e.invalidMsg)
		e.mu.Unlock()
		slog.Warn("spacemouse: invalid settings input", "control", controlID, "value", rawValue, "err", err)
		_, _ = e.api.TaskPanels().Update(spec)
		return
	}
	e.commitLiveTuning()
	label := e.tuning.sensitivityLabel()
	spec := buildSettingsPanelSpec(e.tuning, "", "")
	e.mu.Unlock()
	if controlID == ControlOverallSpeed {
		_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SensitivityCommandID, DisplayName: label})
	}
	_, _ = e.api.TaskPanels().Update(spec)
}

func (e *Engine) commitLiveTuning() {
	e.invalidCtrl, e.invalidMsg = "", ""
	e.cfg = e.tuning.Config()
	if idx, ok := presetIndexForScale(e.tuning.OverallScale); ok {
		e.sensIdx = idx
	}
}

func (e *Engine) handleTaskPanelApplied(ev []byte) {
	var ap wire.TaskPanelAppliedEvent
	if json.Unmarshal(ev, &ap) != nil || ap.ID != SettingsPanelID {
		return
	}
	e.mu.Lock()
	e.savedTuning = e.tuning
	e.invalidCtrl, e.invalidMsg = "", ""
	spec := buildSettingsPanelSpec(e.tuning, "", "")
	e.mu.Unlock()
	_, _ = e.api.TaskPanels().Update(spec)
}

func (e *Engine) handleTaskPanelClosed(ev []byte) {
	var cl wire.TaskPanelClosedEvent
	if json.Unmarshal(ev, &cl) != nil || cl.ID != SettingsPanelID {
		return
	}
	label := e.finishSettingsPanel(cl.Accepted)
	_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SettingsCommandID, Active: false})
	if !cl.Accepted {
		_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SensitivityCommandID, DisplayName: label})
	}
}

func (e *Engine) finishSettingsPanel(accepted bool) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.panelOpen = false
	e.invalidCtrl, e.invalidMsg = "", ""
	if accepted {
		e.savedTuning = e.tuning
		return e.tuning.sensitivityLabel()
	}
	e.tuning = e.savedTuning
	e.commitLiveTuning()
	return e.tuning.sensitivityLabel()
}

func buildSettingsPanelSpec(t Tuning, invalidID, invalidMsg string) wire.TaskPanelSpec {
	return wire.TaskPanelSpec{
		ID:            SettingsPanelID,
		Title:         "6-DOF Settings",
		OKLabel:       "OK",
		CancelLabel:   "Cancel",
		ApplyNewLabel: "Apply",
		OKDisabled:    invalidMsg != "",
		WidthPx:       settingsPanelWidthPx,
		Controls:      settingsControls(t, invalidID, invalidMsg),
	}
}

func settingsControls(t Tuning, invalidID, invalidMsg string) []wire.PanelControlSpec {
	v := validationMap(invalidID, invalidMsg)
	return []wire.PanelControlSpec{
		speedSlider(ControlOverallSpeed, "Overall", "Scale all 6-DOF motion axes together.", t.OverallScale, v[ControlOverallSpeed]),
		speedSlider(ControlPanSpeed, "Pan", "Scale camera translation speed.", t.PanScale, v[ControlPanSpeed]),
		speedSlider(ControlZoomSpeed, "Zoom", "Scale camera dolly zoom speed.", t.ZoomScale, v[ControlZoomSpeed]),
		speedSlider(ControlOrbitSpeed, "Orbit", "Scale camera orbit and roll speed.", t.OrbitScale, v[ControlOrbitSpeed]),
		deadzoneSlider(t.Deadzone, v[ControlDeadzone]),
		{Kind: types.PanelSeparator},
		checkBoxControl(ControlDominantAxis, "Dominant Axis", "Move only along the single strongest deflected axis.", t.DominantAxis, v[ControlDominantAxis]),
		checkBoxControl(ControlInvertZoom, "Invert Zoom", "Reverse push/pull dolly zoom direction.", t.InvertZoom, v[ControlInvertZoom]),
	}
}

func validationMap(invalidID, invalidMsg string) map[string]string {
	if invalidID == "" {
		return nil
	}
	return map[string]string{invalidID: invalidMsg}
}

func speedSlider(id, text, tip string, val float64, validation string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind: types.PanelSlider, ID: id, Text: text, Tooltip: tip, Unit: "x",
		Value: formatMetric(val), Min: minSpeedScale, Max: maxSpeedScale, Step: speedStep,
		ValidationText: validation,
	}
}

func deadzoneSlider(val float64, validation string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind: types.PanelSlider, ID: ControlDeadzone, Text: "Deadzone",
		Tooltip:        "Ignore small puck deflections at or below this threshold.",
		Value:          formatMetric(val),
		Min:            minDeadzone,
		Max:            maxDeadzone,
		Step:           deadzoneStep,
		ValidationText: validation,
	}
}

func checkBoxControl(id, text, tip string, checked bool, validation string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind: types.PanelCheckBox, ID: id, Text: text, Tooltip: tip,
		Value: strconv.FormatBool(checked), ValidationText: validation,
	}
}
