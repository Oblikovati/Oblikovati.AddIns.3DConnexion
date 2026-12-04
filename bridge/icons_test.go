// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestEmbeddedCommandIconsArePureSVG11DualTheme(t *testing.T) {
	specs := []struct {
		key     string
		viewBox string
		size    string
	}{
		{iconToggle32, "0 0 32 32", "32"},
		{iconHomeView16, "0 0 16 16", "16"},
		{iconSensitivity16, "0 0 16 16", "16"},
		{iconSettings16, "0 0 16 16", "16"},
	}
	for _, tc := range specs {
		raw := iconSVG(tc.key)
		if raw == "" {
			t.Fatalf("icon %q is empty", tc.key)
		}
		assertPureSVG11DualTheme(t, tc.key, raw, tc.viewBox, tc.size)
	}
	if got := iconSVG("does-not-exist"); got != "" {
		t.Fatalf("expected empty string for missing icon, got %q", got)
	}
}

func assertPureSVG11DualTheme(t *testing.T, name, raw, wantViewBox, wantSize string) {
	t.Helper()
	lower := strings.ToLower(raw)
	for _, banned := range []string{"<style", "<script", "<foreignobject", "<image", "<filter", "var(--", "currentcolor", "#00ff00", "#ff0000"} {
		if strings.Contains(lower, banned) {
			t.Errorf("%s contains forbidden non-Pure-SVG-1.1 or legacy sentinel token %q", name, banned)
		}
	}

	dec := xml.NewDecoder(strings.NewReader(raw))
	var sawSVG, sawTitle, sawDesc, sawBody, sawAccent bool
	shapeCount := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%s invalid XML: %v", name, err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attrs := attrMap(se.Attr)
		switch se.Name.Local {
		case "svg":
			sawSVG = true
			if se.Name.Space != "http://www.w3.org/2000/svg" {
				t.Errorf("%s xmlns = %q", name, se.Name.Space)
			}
			if attrs["viewBox"] != wantViewBox || attrs["width"] != wantSize || attrs["height"] != wantSize {
				t.Errorf("%s dimensions = viewBox=%q %sx%s, want %q %sx%s",
					name, attrs["viewBox"], attrs["width"], attrs["height"], wantViewBox, wantSize, wantSize)
			}
			if attrs["role"] != "img" || attrs["aria-label"] == "" {
				t.Errorf("%s missing role=img or aria-label", name)
			}
		case "title":
			sawTitle = true
		case "desc":
			sawDesc = true
		case "g":
			if attrs["id"] == "layer-body" {
				sawBody = true
			}
			if attrs["id"] == "layer-accent" {
				sawAccent = true
			}
		case "path", "ellipse", "circle", "polygon", "line", "rect":
			shapeCount++
			cls := attrs["class"]
			if !strings.Contains(cls, "f-") && !strings.Contains(cls, "s-") {
				t.Errorf("%s <%s> missing dual-theme semantic f-*/s-* class: %q", name, se.Name.Local, cls)
			}
			if attrs["fill"] == "" && attrs["stroke"] == "" {
				t.Errorf("%s <%s> missing explicit fallback fill/stroke attributes", name, se.Name.Local)
			}
		}
	}
	if !sawSVG || !sawTitle || !sawDesc || !sawBody || !sawAccent || shapeCount == 0 {
		t.Errorf("%s incomplete dual-theme structure: svg=%v title=%v desc=%v body=%v accent=%v shapes=%d",
			name, sawSVG, sawTitle, sawDesc, sawBody, sawAccent, shapeCount)
	}
}

func attrMap(attrs []xml.Attr) map[string]string {
	m := make(map[string]string, len(attrs))
	for _, a := range attrs {
		m[a.Name.Local] = a.Value
	}
	return m
}
