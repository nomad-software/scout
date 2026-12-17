package icons

import (
	"bytes"
	"io/fs"
	"strings"
	"testing"
)

func TestAllIconsLoadValidSVG(t *testing.T) {
	if len(Names) == 0 {
		t.Fatal("Names is empty")
	}
	listed := make(map[string]bool, len(Names))
	for _, name := range Names {
		listed[name] = true
		data, err := SVG(name)
		if err != nil {
			t.Errorf("SVG(%q) error: %v", name, err)
			continue
		}
		if !bytes.Contains(data, []byte("<svg")) {
			t.Errorf("SVG(%q) does not contain <svg", name)
		}
		if !bytes.Contains(data, []byte("currentColor")) {
			t.Errorf("SVG(%q) does not use currentColor for theme tinting", name)
		}
	}

	// Ensure every embedded svg/*.svg file is exported in Names.
	entries, err := fs.ReadDir(files, "svg")
	if err != nil {
		t.Fatalf("ReadDir(svg): %v", err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".svg") {
			continue
		}
		base := strings.TrimSuffix(e.Name(), ".svg")
		if !listed[base] {
			t.Errorf("embedded icon %q is missing from icons.Names", base)
		}
	}

	if _, err := SVG("nonexistent_icon"); err == nil {
		t.Errorf("SVG(nonexistent_icon) expected error, got nil")
	}
}
