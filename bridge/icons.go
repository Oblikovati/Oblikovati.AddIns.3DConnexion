// SPDX-License-Identifier: GPL-2.0-only

package bridge

import "embed"

// iconFS embeds the Pure SVG 1.1 Dual-Theme command glyphs for View ▸ Navigation.
//
//go:embed icons/*.svg
var iconFS embed.FS

const (
	iconToggle32      = "cmd-spacemouse-toggle-32"
	iconHomeView16    = "cmd-home-view-16"
	iconSensitivity16 = "cmd-sensitivity-16"
	iconSettings16    = "cmd-settings-16"
)

// iconSVG returns the embedded inline SVG markup for name, or empty string if absent.
func iconSVG(name string) string {
	raw, err := iconFS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		return ""
	}
	return string(raw)
}
