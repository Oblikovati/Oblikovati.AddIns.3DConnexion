// SPDX-License-Identifier: GPL-2.0-only

// Package releaseguard holds guards on the add-in's release identity and UI tier metadata.
// It is test-only: the guards run in the ordinary `go test ./...` sweep.
package releaseguard_test

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// addInIDPattern pulls the literal out of `const addInID = "..."` in export.go / export_wasm.go.
// export.go is read as text rather than imported because package main is cgo, and the CI
// test legs run with CGO_ENABLED=0.
var addInIDPattern = regexp.MustCompile(`(?m)^const addInID = "([^"]+)"`)

const canonicalAddInID = "com.oblikovati.3d-connexion"

// TestAddInIDMatchesManifest fails when the compiled-in add-in id drifts from manifest.json.
func TestAddInIDMatchesManifest(t *testing.T) {
	m := loadManifest(t)
	if m.ID != canonicalAddInID {
		t.Fatalf("manifest.json id = %q, want %q", m.ID, canonicalAddInID)
	}
	for _, file := range []string{"../export.go", "../export_wasm.go"} {
		if got := constantID(t, file); got != m.ID {
			t.Errorf("%s addInID = %q, want manifest id %q", file, got, m.ID)
		}
	}
}

// TestManifestDeclaresUtilityUITierAndV0168Contract verifies the v0.168.0 Tier 2 Utility
// manifest metadata (uiTier, apiCompat, iconSvg).
func TestManifestDeclaresUtilityUITierAndV0168Contract(t *testing.T) {
	m := loadManifest(t)
	if m.UITier != types.UITierUtility || !m.UITier.Valid() {
		t.Errorf("manifest uiTier = %q, want %q", m.UITier, types.UITierUtility)
	}
	if m.APICompat != "0.168" {
		t.Errorf("manifest apiCompat = %q, want \"0.168\"", m.APICompat)
	}
	if m.IconSVG != "icon.svg" {
		t.Errorf("manifest iconSvg = %q, want \"icon.svg\"", m.IconSVG)
	}
}

// TestCatalogIconIsPureSVG11DualTheme verifies the root 64x64 icon.svg referenced by
// manifest.json conforms to Pure SVG 1.1 Dual-Theme rules.
func TestCatalogIconIsPureSVG11DualTheme(t *testing.T) {
	m := loadManifest(t)
	rawBytes, err := os.ReadFile("../" + m.IconSVG)
	if err != nil {
		t.Fatalf("read %s: %v", m.IconSVG, err)
	}
	raw := string(rawBytes)
	lower := strings.ToLower(raw)
	for _, banned := range []string{"<style", "<script", "<foreignobject", "<image", "<filter", "var(--", "currentcolor"} {
		if strings.Contains(lower, banned) {
			t.Errorf("icon.svg contains forbidden token %q", banned)
		}
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	var sawBody, sawAccent bool
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("icon.svg invalid XML: %v", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attrs := make(map[string]string, len(se.Attr))
		for _, a := range se.Attr {
			attrs[a.Name.Local] = a.Value
		}
		if se.Name.Local == "svg" && (attrs["viewBox"] != "0 0 64 64" || attrs["width"] != "64" || attrs["height"] != "64") {
			t.Errorf("icon.svg dimensions = viewBox=%q %sx%s, want 0 0 64 64 64x64",
				attrs["viewBox"], attrs["width"], attrs["height"])
		}
		if se.Name.Local == "g" && attrs["id"] == "layer-body" {
			sawBody = true
		}
		if se.Name.Local == "g" && attrs["id"] == "layer-accent" {
			sawAccent = true
		}
	}
	if !sawBody || !sawAccent {
		t.Errorf("icon.svg missing layer-body (%v) or layer-accent (%v)", sawBody, sawAccent)
	}
}

func loadManifest(t *testing.T) wire.AddInManifest {
	t.Helper()
	raw, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatalf("read manifest.json: %v", err)
	}
	var m wire.AddInManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parse manifest.json: %v", err)
	}
	if m.ID == "" {
		t.Fatal("manifest.json has no \"id\" — the catalogue publishes and authorizes by it")
	}
	return m
}

func constantID(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	m := addInIDPattern.FindSubmatch(raw)
	if m == nil {
		t.Fatalf("%s no longer declares `const addInID = \"...\"`", path)
	}
	return string(m[1])
}
