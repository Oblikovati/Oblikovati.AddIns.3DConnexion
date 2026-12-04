// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// Command IDs owned by the SpaceMouse add-in on View ▸ Navigation.
const (
	// ToggleCommandID enables or pauses SpaceMouse camera navigation.
	ToggleCommandID = "SpaceMouse.Toggle"
	// HomeCommandID resets the camera to a fitted top-right isometric orientation.
	HomeCommandID = "SpaceMouse.Home"
	// SensitivityCommandID cycles Low, Medium, and High overall speed scales.
	SensitivityCommandID = "SpaceMouse.Sensitivity"
	// SettingsCommandID opens or closes the on-demand 6-DOF Settings task panel.
	SettingsCommandID = "SpaceMouse.Settings"
)

const (
	ribbonTab   = "View"
	ribbonPanel = "Navigation"
)

func targetRibbons() []types.RibbonKey {
	return []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon, types.DrawingRibbon}
}

func ribbonCommands() []wire.CreateCommandArgs {
	return []wire.CreateCommandArgs{
		toggleCommandSpec(),
		smallCommandSpec(HomeCommandID, "Home View", "Home Isometric View",
			"Recenter: isometric view, fit the model to the window.", iconHomeView16),
		smallCommandSpec(SensitivityCommandID, "Sensitivity: Medium", "Cycle Sensitivity",
			"Cycle navigation speed: Low, Medium, High.", iconSensitivity16),
		smallCommandSpec(SettingsCommandID, "6-DOF Settings", "SpaceMouse Settings",
			"Open 6-DOF speed, deadzone, dominant-axis, and zoom settings.", iconSettings16),
	}
}

func toggleCommandSpec() wire.CreateCommandArgs {
	return wire.CreateCommandArgs{
		ID:           ToggleCommandID,
		DisplayName:  "SpaceMouse",
		TooltipTitle: "SpaceMouse Navigation",
		Tooltip:      "Enable or disable SpaceMouse camera navigation.",
		Ribbon:       types.PartRibbon,
		Ribbons:      targetRibbons(),
		Tab:          ribbonTab,
		Category:     ribbonPanel,
		Placement:    types.PlacementRibbon,
		Kind:         types.ToggleControl,
		ButtonStyle:  types.LargeIconButton,
		IconSVG:      iconSVG(iconToggle32),
	}
}

func smallCommandSpec(id, name, title, tip, iconKey string) wire.CreateCommandArgs {
	svg := iconSVG(iconKey)
	return wire.CreateCommandArgs{
		ID:           id,
		DisplayName:  name,
		TooltipTitle: title,
		Tooltip:      tip,
		Ribbon:       types.PartRibbon,
		Ribbons:      targetRibbons(),
		Tab:          ribbonTab,
		Category:     ribbonPanel,
		Placement:    types.PlacementRibbon,
		Kind:         types.ButtonControl,
		ButtonStyle:  types.SmallIconButton,
		IconSVG:      svg,
		IconSmallSVG: svg,
	}
}

func (e *Engine) registerCommands() error {
	for _, spec := range ribbonCommands() {
		if _, err := e.api.Commands().Create(spec); err != nil {
			return err
		}
	}
	e.mu.Lock()
	active := e.enabled
	e.mu.Unlock()
	_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: ToggleCommandID, Active: active})
	return nil
}

// Notify dispatches host events delivered over the C/WASM ABI (command triggers and
// on-demand 6-DOF Settings task-panel edits).
//
//	eng.Notify([]byte(`{"type":"command.started","command":"SpaceMouse.Toggle"}`))
func (e *Engine) Notify(ev []byte) {
	var env struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(ev, &env) != nil {
		return
	}
	switch env.Type {
	case wire.EventCommandStarted:
		e.handleCommandStarted(ev)
	case wire.EventPanelValueChanged:
		e.handlePanelValueChanged(ev)
	case wire.EventTaskPanelApplied:
		e.handleTaskPanelApplied(ev)
	case wire.EventTaskPanelClosed:
		e.handleTaskPanelClosed(ev)
	}
}

func (e *Engine) handleCommandStarted(ev []byte) {
	var c wire.CommandStartedEvent
	if json.Unmarshal(ev, &c) == nil {
		e.dispatchCommand(c.Command)
	}
}

func (e *Engine) dispatchCommand(id string) {
	switch id {
	case ToggleCommandID:
		e.toggleEnabled()
	case HomeCommandID:
		e.homeView()
	case SensitivityCommandID:
		e.cycleSensitivity()
	case SettingsCommandID:
		e.toggleSettingsPanel()
	}
}

func (e *Engine) toggleEnabled() {
	e.mu.Lock()
	e.enabled = !e.enabled
	on := e.enabled
	e.mu.Unlock()
	_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: ToggleCommandID, Active: on})
}

func (e *Engine) homeView() {
	_, _ = e.api.View().SetOrientation(wire.SetOrientationArgs{
		Orientation: types.IsoTopRightViewOrientation, Fit: true,
	})
}

func (e *Engine) cycleSensitivity() {
	e.mu.Lock()
	e.sensIdx = (e.sensIdx + 1) % len(sensitivityPresets)
	e.tuning.OverallScale = sensitivityPresets[e.sensIdx].scale
	e.cfg = e.tuning.Config()
	label := e.tuning.sensitivityLabel()
	open := e.panelOpen
	spec := buildSettingsPanelSpec(e.tuning, e.invalidCtrl, e.invalidMsg)
	e.mu.Unlock()
	_, _ = e.api.Commands().SetState(wire.SetCommandStateArgs{ID: SensitivityCommandID, DisplayName: label})
	if open {
		_, _ = e.api.TaskPanels().Update(spec)
	}
}
