// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/spacemouse/device"
)

type settingsNotifyEvent interface {
	wire.CommandStartedEvent | wire.PanelValueChangedEvent | wire.TaskPanelAppliedEvent | wire.TaskPanelClosedEvent
}

func notifyJSON[E settingsNotifyEvent](t *testing.T, eng *Engine, payload E) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	eng.Notify(raw)
}

func sendValueChanged(t *testing.T, eng *Engine, controlID, value string) {
	t.Helper()
	notifyJSON(t, eng, wire.PanelValueChangedEvent{
		Type:      wire.EventPanelValueChanged,
		WindowId:  SettingsPanelID,
		ControlId: controlID,
		Value:     value,
	})
}

func lastShownPanel(t *testing.T, host *fakeHost) wire.TaskPanelSpec {
	t.Helper()
	var args wire.ShowTaskPanelArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodTaskPanelShow), &args); err != nil {
		t.Fatalf("unmarshal ShowTaskPanelArgs: %v", err)
	}
	return args.Panel
}

func lastUpdatedPanel(t *testing.T, host *fakeHost) wire.TaskPanelSpec {
	t.Helper()
	var args wire.UpdateTaskPanelArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodTaskPanelUpdate), &args); err != nil {
		t.Fatalf("unmarshal UpdateTaskPanelArgs: %v", err)
	}
	return args.Panel
}

func findControl(t *testing.T, spec wire.TaskPanelSpec, id string) wire.PanelControlSpec {
	t.Helper()
	for _, c := range spec.Controls {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("control %q not found in TaskPanel %q", id, spec.ID)
	return wire.PanelControlSpec{}
}

func TestSettingsCommandTogglesOnDemandTaskPanel(t *testing.T) {
	eng, host := newEngine(t)

	// First click opens the TaskPanel and highlights SpaceMouse.Settings.
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})
	if host.countOf(wire.MethodTaskPanelShow) != 1 {
		t.Fatalf("TaskPanelShow count = %d, want 1", host.countOf(wire.MethodTaskPanelShow))
	}
	shown := lastShownPanel(t, host)
	if shown.ID != SettingsPanelID || shown.Title != "6-DOF Settings" || shown.ApplyNewLabel != "Apply" {
		t.Fatalf("unexpected TaskPanel header: %+v", shown)
	}

	wantSliders := []string{ControlOverallSpeed, ControlPanSpeed, ControlZoomSpeed, ControlOrbitSpeed, ControlDeadzone}
	for _, id := range wantSliders {
		if ctrl := findControl(t, shown, id); ctrl.Kind != types.PanelSlider {
			t.Errorf("control %q kind = %v, want PanelSlider", id, ctrl.Kind)
		}
	}
	for _, id := range []string{ControlDominantAxis, ControlInvertZoom} {
		if ctrl := findControl(t, shown, id); ctrl.Kind != types.PanelCheckBox || ctrl.Value != "false" {
			t.Errorf("checkbox %q = %+v, want PanelCheckBox false", id, ctrl)
		}
	}

	// Second click closes the open TaskPanel and clears the active state.
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})
	if host.countOf(wire.MethodTaskPanelClose) != 1 {
		t.Fatalf("TaskPanelClose count = %d, want 1", host.countOf(wire.MethodTaskPanelClose))
	}
	var closeArgs wire.CloseTaskPanelArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodTaskPanelClose), &closeArgs); err != nil {
		t.Fatal(err)
	}
	if closeArgs.ID != SettingsPanelID {
		t.Fatalf("closed panel ID = %q, want %q", closeArgs.ID, SettingsPanelID)
	}
}

func TestSettingsPanelValueChangedUpdatesLiveNavigationConfig(t *testing.T) {
	eng, host := newEngine(t)
	base := DefaultTuning().Config()
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})

	sendValueChanged(t, eng, ControlOverallSpeed, "1.5")
	sendValueChanged(t, eng, ControlPanSpeed, "2")
	sendValueChanged(t, eng, ControlZoomSpeed, "0.5")
	sendValueChanged(t, eng, ControlOrbitSpeed, "3")
	sendValueChanged(t, eng, ControlDeadzone, "0.08")
	sendValueChanged(t, eng, ControlDominantAxis, "true")
	sendValueChanged(t, eng, ControlInvertZoom, "true")

	cfg := eng.Config()
	if math.Abs(cfg.PanSpeed-base.PanSpeed*3.0) > 1e-9 {
		t.Errorf("PanSpeed = %v, want %v", cfg.PanSpeed, base.PanSpeed*3.0)
	}
	if math.Abs(cfg.ZoomSpeed-base.ZoomSpeed*0.75) > 1e-9 {
		t.Errorf("ZoomSpeed = %v, want %v", cfg.ZoomSpeed, base.ZoomSpeed*0.75)
	}
	if math.Abs(cfg.OrbitSpeed-base.OrbitSpeed*4.5) > 1e-9 || math.Abs(cfg.RollSpeed-base.RollSpeed*4.5) > 1e-9 {
		t.Errorf("Orbit/Roll speeds = (%v, %v), want (%v, %v)", cfg.OrbitSpeed, cfg.RollSpeed, base.OrbitSpeed*4.5, base.RollSpeed*4.5)
	}
	if math.Abs(cfg.Deadzone-0.08) > 1e-9 || !cfg.DominantAxis || !cfg.InvertZoom {
		t.Errorf("Deadzone/flags = (%v, %v, %v), want (0.08, true, true)", cfg.Deadzone, cfg.DominantAxis, cfg.InvertZoom)
	}

	// Custom overall speed relabels the Sensitivity button cleanly ("Sensitivity: 1.5x").
	var st wire.SetCommandStateArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodCommandsSetState), &st); err != nil {
		t.Fatal(err)
	}
	if st.ID != SensitivityCommandID || st.DisplayName != "Sensitivity: 1.5x" {
		t.Errorf("SetState = %+v, want Sensitivity: 1.5x", st)
	}

	// Verify live camera motion honors DominantAxis + InvertZoom + Deadzone immediately.
	eng.onSample(device.MotionSample{Tx: 0.2, Tz: 0.5, Period: time.Second})
	var cam wire.SetCameraArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodViewSetCamera), &cam); err != nil {
		t.Fatal(err)
	}
	if cam.Eye.DistanceTo(cam.Target) <= 10 || math.Abs(cam.Eye.Y) > 1e-6 {
		t.Fatalf("expected pure inverted dolly away from target, got eye=%+v", cam.Eye)
	}
}

func TestSettingsPanelApplyCommitsAndCancelRollsBackUnappliedEdits(t *testing.T) {
	eng, host := newEngine(t)
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})

	// Edit overall to Low (0.5) and click Apply ("taskPanel.applied").
	sendValueChanged(t, eng, ControlOverallSpeed, "0.5")
	notifyJSON(t, eng, wire.TaskPanelAppliedEvent{Type: wire.EventTaskPanelApplied, ID: SettingsPanelID})

	// Make a further unapplied edit, then Cancel ("taskPanel.closed", Accepted: false).
	sendValueChanged(t, eng, ControlOverallSpeed, "2")
	sendValueChanged(t, eng, ControlInvertZoom, "true")
	notifyJSON(t, eng, wire.TaskPanelClosedEvent{Type: wire.EventTaskPanelClosed, ID: SettingsPanelID, Accepted: false})

	got := eng.Tuning()
	if got.OverallScale != 0.5 || got.InvertZoom {
		t.Fatalf("Cancel should roll back to Applied state (0.5, false), got %+v", got)
	}
	var st wire.SetCommandStateArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodCommandsSetState), &st); err != nil {
		t.Fatal(err)
	}
	if st.ID != SensitivityCommandID || st.DisplayName != "Sensitivity: Low" {
		t.Errorf("Sensitivity label after Cancel = %+v, want Sensitivity: Low", st)
	}

	// Re-open, edit Pan, and accept with OK ("Accepted: true").
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})
	sendValueChanged(t, eng, ControlPanSpeed, "1.8")
	notifyJSON(t, eng, wire.TaskPanelClosedEvent{Type: wire.EventTaskPanelClosed, ID: SettingsPanelID, Accepted: true})
	if eng.Tuning().PanScale != 1.8 {
		t.Fatalf("OK did not retain PanScale=1.8: %+v", eng.Tuning())
	}
}

func TestSensitivityCycleSyncsOpenSettingsPanel(t *testing.T) {
	eng, host := newEngine(t)
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})
	updatesBefore := host.countOf(wire.MethodTaskPanelUpdate)

	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SensitivityCommandID})
	if host.countOf(wire.MethodTaskPanelUpdate) != updatesBefore+1 {
		t.Fatal("cycling sensitivity while TaskPanel is open should refresh the panel")
	}
	updated := lastUpdatedPanel(t, host)
	if overall := findControl(t, updated, ControlOverallSpeed); overall.Value != "2" {
		t.Fatalf("overall control value = %q, want \"2\" (High)", overall.Value)
	}
}

func TestSettingsPanelValidationRejectsMalformedValuesAndIgnoresOtherPanels(t *testing.T) {
	eng, host := newEngine(t)
	notifyJSON(t, eng, wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: SettingsCommandID})

	// Non-numeric, out-of-range, bad bool, and unknown control IDs surface inline validation.
	for _, tc := range []struct{ id, val string }{
		{ControlPanSpeed, "not-a-float"},
		{ControlZoomSpeed, "-1"},
		{ControlDominantAxis, "maybe"},
		{"unknownControl", "1"},
	} {
		sendValueChanged(t, eng, tc.id, tc.val)
		panel := lastUpdatedPanel(t, host)
		if !panel.OKDisabled {
			t.Errorf("invalid input (%s=%q) did not set OKDisabled", tc.id, tc.val)
		}
		if tc.id != "unknownControl" && findControl(t, panel, tc.id).ValidationText == "" {
			t.Errorf("control %q missing ValidationText for bad value %q", tc.id, tc.val)
		}
	}

	// Events for unrelated panels or malformed JSON are ignored.
	updatesBefore := host.countOf(wire.MethodTaskPanelUpdate)
	notifyJSON(t, eng, wire.PanelValueChangedEvent{Type: wire.EventPanelValueChanged, WindowId: "Other.Panel", ControlId: ControlPanSpeed, Value: "2"})
	notifyJSON(t, eng, wire.TaskPanelAppliedEvent{Type: wire.EventTaskPanelApplied, ID: "Other.Panel"})
	notifyJSON(t, eng, wire.TaskPanelClosedEvent{Type: wire.EventTaskPanelClosed, ID: "Other.Panel", Accepted: true})
	eng.Notify([]byte(`{"type":"panel.valueChanged","windowId":123}`))
	eng.Notify([]byte(`{"type":"taskPanel.applied","id":123}`))
	eng.Notify([]byte(`{"type":"taskPanel.closed","id":123}`))
	if host.countOf(wire.MethodTaskPanelUpdate) != updatesBefore {
		t.Fatal("unrelated or malformed TaskPanel events should be ignored")
	}
}
