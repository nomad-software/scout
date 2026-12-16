package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromMissingReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fml", "settings.json")
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom missing file: %v", err)
	}
	def := Default()
	if cfg.Window != def.Window {
		t.Errorf("window = %+v, want %+v", cfg.Window, def.Window)
	}
	if cfg.View.SortColumn != def.View.SortColumn || cfg.View.SortOrder != def.View.SortOrder {
		t.Errorf("sort = (%q, %q), want (%q, %q)", cfg.View.SortColumn, cfg.View.SortOrder, def.View.SortColumn, def.View.SortOrder)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fml", "settings.json")
	want := Default()
	want.Window.Width = 1440
	want.Window.Height = 900
	want.Window.SidebarWidth = 260
	want.View.ShowHidden = true
	want.View.SizeFormat = SizeFormatSI
	want.View.SortColumn = "modified"
	want.View.SortOrder = "desc"
	want.View.ColumnWidths["name"] = 500

	if err := SaveTo(path, want); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got.Window != want.Window {
		t.Errorf("window = %+v, want %+v", got.Window, want.Window)
	}
	if got.View.ShowHidden != want.View.ShowHidden ||
		got.View.SizeFormat != want.View.SizeFormat ||
		got.View.SortColumn != want.View.SortColumn ||
		got.View.SortOrder != want.View.SortOrder ||
		got.View.ColumnWidths["name"] != 500 {
		t.Errorf("view = %+v, want %+v", got.View, want.View)
	}
}

func TestNormalizeClampsInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"window":{"width":10,"height":0,"sidebar_width":-5},"view":{"size_format":"bogus","sort_column":"bogus","sort_order":"sideways"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	def := Default()
	if got.Window != def.Window {
		t.Errorf("window = %+v, want defaults %+v", got.Window, def.Window)
	}
	if got.View.SizeFormat != def.View.SizeFormat {
		t.Errorf("size_format = %q, want default %q", got.View.SizeFormat, def.View.SizeFormat)
	}
	if got.View.SortColumn != def.View.SortColumn || got.View.SortOrder != def.View.SortOrder {
		t.Errorf("sort = (%q, %q), want defaults", got.View.SortColumn, got.View.SortOrder)
	}
}
