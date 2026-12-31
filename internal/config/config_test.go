package config

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadFromMissingReturnsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scout", "settings.json")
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
	if cfg.UI != def.UI || !cfg.UI.ShowToolbar {
		t.Errorf("ui = %+v, want %+v", cfg.UI, def.UI)
	}
	if cfg.Search != def.Search || cfg.Search.MaxDepth != DefaultSearchDepth {
		t.Errorf("search = %+v, want default MaxDepth=%d", cfg.Search, DefaultSearchDepth)
	}
	if len(cfg.CustomActions) != 1 || cfg.CustomActions[0].Name != "Compress to ZIP" || cfg.CustomActions[0].Target != CustomActionAll {
		t.Errorf("default custom_actions = %+v, want Compress to ZIP default", cfg.CustomActions)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scout", "settings.json")
	want := Default()
	want.Window.Width = 1440
	want.Window.Height = 900
	want.Window.SidebarWidth = 260
	want.View.ShowHidden = true
	want.View.SizeFormat = SizeFormatSI
	want.View.SortColumn = "modified"
	want.View.SortOrder = "desc"
	want.View.Columns = []string{"name", "size", "modified", "permissions"}
	want.View.ColumnWidths["name"] = 500
	want.View.ColumnAlignments["size"] = AlignLeft
	want.View.ColumnAlignments["modified"] = AlignRight
	want.View.ColumnAlignments["permissions"] = AlignRight
	want.UI.Theme = ThemeDark
	want.UI.ShowToolbar = false
	want.Search.MaxDepth = 8
	want.CustomActions = []CustomAction{
		{Name: "Open in VS Code", Command: "code", Target: CustomActionAll},
		{Name: "Count Lines", Command: "wc -l %F", Target: CustomActionFiles},
	}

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
		got.View.ColumnWidths["name"] != 500 ||
		len(got.View.Columns) != 4 ||
		got.View.ColumnAlignment("size") != AlignLeft ||
		got.View.ColumnAlignment("modified") != AlignRight ||
		got.View.ColumnAlignment("permissions") != AlignRight {
		t.Errorf("view = %+v, want %+v", got.View, want.View)
	}
	if got.UI != want.UI {
		t.Errorf("ui = %+v, want %+v", got.UI, want.UI)
	}
	if got.Search != want.Search {
		t.Errorf("search = %+v, want %+v", got.Search, want.Search)
	}
	if len(got.CustomActions) != 2 || got.CustomActions[0] != want.CustomActions[0] || got.CustomActions[1] != want.CustomActions[1] {
		t.Errorf("custom_actions = %+v, want %+v", got.CustomActions, want.CustomActions)
	}
}

func TestNormalizeClampsInvalidValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"window":{"width":10,"height":0,"sidebar_width":-5},"view":{"size_format":"bogus","sort_column":"bogus","sort_order":"sideways","columns":["size","bogus","size"],"column_alignments":{"size":"center","modified":"up","permissions":"nope"}},"ui":{"theme":"neon"},"search":{"max_depth":999},"custom_actions":[{"name":"","command":"echo hi"},{"name":" Run ","command":" echo ","target":"bogus"}]}`), 0o644); err != nil {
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
	if len(got.View.Columns) != 2 || got.View.Columns[0] != "name" || got.View.Columns[1] != "size" {
		t.Errorf("columns = %v, want [name size] (name always included)", got.View.Columns)
	}
	if got.View.ColumnAlignment("size") != AlignRight ||
		got.View.ColumnAlignment("modified") != AlignLeft ||
		got.View.ColumnAlignment("permissions") != AlignLeft {
		t.Errorf("column_alignments = %+v, want defaults", got.View.ColumnAlignments)
	}
	if got.View.ColumnWidths["trailing"] != DefaultTrailingWidth {
		t.Errorf("trailing width = %d, want %d", got.View.ColumnWidths["trailing"], DefaultTrailingWidth)
	}
	if got.UI.Theme != def.UI.Theme {
		t.Errorf("ui.theme = %q, want default %q", got.UI.Theme, def.UI.Theme)
	}
	if got.Search.MaxDepth != MaxSearchDepth {
		t.Errorf("search.max_depth = %d, want clamped %d", got.Search.MaxDepth, MaxSearchDepth)
	}
	if len(got.CustomActions) != 1 || got.CustomActions[0] != (CustomAction{Name: "Run", Command: "echo", Target: CustomActionAll}) {
		t.Errorf("custom_actions = %+v, want single normalized Run action", got.CustomActions)
	}
}

func TestEmptyCustomActionsPersistsAcrossReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	cfg.CustomActions = []CustomAction{}
	if err := SaveTo(path, cfg); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(got.CustomActions) != 0 {
		t.Errorf("reloaded custom_actions = %+v, want empty slice", got.CustomActions)
	}
}

func TestKeybindingsRoundTripAndClashes(t *testing.T) {
	if got := Clashes(DefaultKeybindings); len(got) != 0 {
		t.Fatalf("DefaultKeybindings has clashes: %v", got)
	}

	for range 20 {
		got := Clashes(map[string]string{
			"copy":     "Ctrl+C",
			"cut":      "ctrl + c",
			"search":   "Ctrl+F",
			"new_file": "",
			"refresh":  "F5",
			"rename":   "f5",
		})
		want := []Clash{
			{Key: "Ctrl+C", Actions: []string{"copy", "cut"}},
			{Key: "F5", Actions: []string{"refresh", "rename"}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("Clashes = %+v, want %+v", got, want)
		}
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	cfg := Default()
	cfg.Keybindings["refresh"] = "Ctrl+R"
	cfg.Keybindings["quit"] = ""
	cfg.Keybindings["unknown_action"] = "Ctrl+Alt+Z"
	if err := SaveTo(path, cfg); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	want := maps.Clone(DefaultKeybindings)
	want["refresh"] = "Ctrl+R"
	want["quit"] = ""
	if !maps.Equal(got.Keybindings, want) {
		t.Errorf("Keybindings = %+v, want %+v", got.Keybindings, want)
	}
	if s := (Clash{Key: "Ctrl+C", Actions: []string{"copy", "cut"}}).String(); s != "Ctrl+C (copy, cut)" {
		t.Errorf("Clash.String = %q", s)
	}
}

func TestLoadFromCorruptJSONAndNullKeybindings(t *testing.T) {
	badPath := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badPath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(badPath)
	if err == nil {
		t.Errorf("LoadFrom corrupt JSON expected error, got nil")
	}
	if got.Window != Default().Window {
		t.Errorf("corrupt JSON fallback window = %+v, want defaults", got.Window)
	}

	nullPath := filepath.Join(t.TempDir(), "null_kb.json")
	if err := os.WriteFile(nullPath, []byte(`{"keybindings": null, "search": {"max_depth": 0}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got2, err := LoadFrom(nullPath)
	if err != nil {
		t.Fatalf("LoadFrom null keybindings: %v", err)
	}
	if !maps.Equal(got2.Keybindings, DefaultKeybindings) {
		t.Errorf("null keybindings should restore defaults: %+v", got2.Keybindings)
	}
	if got2.Search.MaxDepth != DefaultSearchDepth {
		t.Errorf("max_depth 0 = %d, want default %d", got2.Search.MaxDepth, DefaultSearchDepth)
	}
	if !got2.UI.ShowToolbar {
		t.Errorf("missing show_toolbar should default to true")
	}

	if p, err := DefaultPath(); err != nil || filepath.Base(p) != "settings.json" {
		t.Errorf("DefaultPath() = (%q, %v), want .../settings.json", p, err)
	}

	var empty ViewSettings
	if empty.ColumnAlignment("size") != AlignRight || empty.ColumnAlignment("modified") != AlignLeft {
		t.Errorf("nil ColumnAlignments fallback failed")
	}
}

func TestNormalizeColumnWidthsAndIOErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "widths.json")
	raw := `{"view":{"column_widths":{"name":0,"size":-20,"bogus":-5,"trailing":0,"modified":180}}}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	def := Default().View.ColumnWidths
	if got.View.ColumnWidths["name"] != def["name"] {
		t.Errorf("name width = %d, want default %d", got.View.ColumnWidths["name"], def["name"])
	}
	if got.View.ColumnWidths["size"] != def["size"] {
		t.Errorf("size width = %d, want default %d", got.View.ColumnWidths["size"], def["size"])
	}
	if _, exists := got.View.ColumnWidths["bogus"]; exists {
		t.Errorf("negative unknown column width should be removed, got %+v", got.View.ColumnWidths)
	}
	if got.View.ColumnWidths["modified"] != 180 {
		t.Errorf("valid modified width = %d, want 180", got.View.ColumnWidths["modified"])
	}
	if got.View.ColumnWidths["trailing"] != DefaultTrailingWidth {
		t.Errorf("trailing width = %d, want %d", got.View.ColumnWidths["trailing"], DefaultTrailingWidth)
	}

	// Reading a directory as a settings file returns an error with safe defaults.
	dirCfg, err := LoadFrom(t.TempDir())
	if err == nil {
		t.Errorf("LoadFrom(dir) expected error, got nil")
	}
	if dirCfg.Window != Default().Window {
		t.Errorf("LoadFrom(dir) did not return default window")
	}

	// SaveTo under a regular file (invalid parent dir) returns an error.
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveTo(filepath.Join(blocker, "settings.json"), Default()); err == nil {
		t.Errorf("SaveTo under regular file expected error, got nil")
	}
}

func TestSaveToDoesNotMutateCallerAndNormalizationEdgeCases(t *testing.T) {
	cfg := Default()
	cfg.View.DateFormat = "   "
	cfg.View.ColumnWidths["bogus_pos"] = 99
	cfg.View.ColumnAlignments["bogus_col"] = "center"
	cfg.Keybindings["unknown_action"] = "Ctrl+9"

	path := filepath.Join(t.TempDir(), "settings.json")
	if err := SaveTo(path, cfg); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}

	// Caller's maps must not be mutated by SaveTo.
	if cfg.View.ColumnWidths["bogus_pos"] != 99 {
		t.Errorf("SaveTo mutated caller ColumnWidths: %+v", cfg.View.ColumnWidths)
	}
	if cfg.View.ColumnAlignments["bogus_col"] != "center" {
		t.Errorf("SaveTo mutated caller ColumnAlignments: %+v", cfg.View.ColumnAlignments)
	}
	if cfg.Keybindings["unknown_action"] != "Ctrl+9" {
		t.Errorf("SaveTo mutated caller Keybindings: %+v", cfg.Keybindings)
	}

	// Persisted file must have normalized values and stripped bogus keys.
	loaded, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if loaded.View.DateFormat != DefaultDateFormat {
		t.Errorf("whitespace DateFormat normalized to %q, want %q", loaded.View.DateFormat, DefaultDateFormat)
	}
	if _, ok := loaded.View.ColumnWidths["bogus_pos"]; ok {
		t.Errorf("positive bogus column width persisted: %+v", loaded.View.ColumnWidths)
	}
	if _, ok := loaded.View.ColumnAlignments["bogus_col"]; ok {
		t.Errorf("bogus column alignment persisted: %+v", loaded.View.ColumnAlignments)
	}
	if _, ok := loaded.Keybindings["unknown_action"]; ok {
		t.Errorf("unknown keybinding persisted: %+v", loaded.Keybindings)
	}

	// Clashes detects modifier-order variations, tabs, and literal '+' keys.
	clashes := Clashes(map[string]string{
		"a": "Ctrl+Shift+N",
		"b": "Shift + Ctrl\t+ n",
		"c": "Ctrl++",
		"d": "ctrl + +",
	})
	if len(clashes) != 2 {
		t.Fatalf("Clashes = %+v, want 2 clashes", clashes)
	}
}

func TestSavedViewsRoundTripAndNormalization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scout", "settings.json")
	cfg := Default()
	cfg.SavedViews = []SavedView{
		{Name: "  Work  ", Width: 1400, Height: 820, Split: true, LeftURL: "file:///home/u/a", RightURL: "file:///home/u/b", Shortcut: "  Ctrl+1  "},
		{Name: "Work", Width: 800, Height: 600, Split: false, LeftURL: "file:///dup"},
		{Name: "Single", Width: 50, Height: 10, Split: false, LeftURL: "file:///tmp", RightURL: "file:///ignored"},
		{Name: "SplitNoRight", Width: 1200, Height: 700, Split: true, LeftURL: "file:///var"},
		{Name: "   ", Width: 1000, Height: 700, LeftURL: "file:///drop-me"},
		{Name: "NoURL", Width: 1000, Height: 700, LeftURL: "   "},
	}

	if err := SaveTo(path, cfg); err != nil {
		t.Fatalf("SaveTo: %v", err)
	}
	// Caller slice must not be mutated by SaveTo.
	if len(cfg.SavedViews) != 6 || cfg.SavedViews[0].Name != "  Work  " || cfg.SavedViews[0].Shortcut != "  Ctrl+1  " {
		t.Errorf("SaveTo mutated caller SavedViews: %+v", cfg.SavedViews)
	}

	got, err := LoadFrom(path)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	want := []SavedView{
		{Name: "Work", Width: 1400, Height: 820, Split: true, LeftURL: "file:///home/u/a", RightURL: "file:///home/u/b", Shortcut: "Ctrl+1"},
		{Name: "Single", Width: DefaultWindowWidth, Height: DefaultWindowHeight, Split: false, LeftURL: "file:///tmp", RightURL: ""},
		{Name: "SplitNoRight", Width: 1200, Height: 700, Split: true, LeftURL: "file:///var", RightURL: "file:///var"},
	}
	if !reflect.DeepEqual(got.SavedViews, want) {
		t.Errorf("loaded SavedViews = %+v, want %+v", got.SavedViews, want)
	}
}

func TestConfigNormalizeEdgeCasesAndDefaultPath(t *testing.T) {
	p, err := DefaultPath()
	if err != nil || !strings.HasSuffix(p, filepath.Join("scout", "settings.json")) {
		t.Errorf("DefaultPath() = (%q, %v)", p, err)
	}

	s := Settings{
		View: ViewSettings{
			Columns:      []string{"size", "unknown", "size"},
			ColumnWidths: map[string]int{"name": -5, "owner": 0, "bogus": 100},
		},
		SavedViews:    nil,
		CustomActions: nil,
		Keybindings:   map[string]string{"back": "Alt+B"},
	}
	s.normalize()
	if len(s.View.Columns) != 2 || s.View.Columns[0] != "name" || s.View.Columns[1] != "size" {
		t.Errorf("normalized Columns = %v, want [name size]", s.View.Columns)
	}
	if s.View.ColumnWidths["name"] != Default().View.ColumnWidths["name"] {
		t.Errorf("normalized name width = %d", s.View.ColumnWidths["name"])
	}
	if _, ok := s.View.ColumnWidths["owner"]; ok {
		t.Errorf("zero-width non-default column 'owner' should be dropped")
	}
	if _, ok := s.View.ColumnWidths["bogus"]; ok {
		t.Errorf("invalid column width 'bogus' should be dropped")
	}
	if s.SavedViews == nil || s.CustomActions == nil {
		t.Errorf("nil slices should normalize to empty non-nil slices")
	}
	if s.Keybindings["back"] != "Alt+B" || s.Keybindings["refresh"] != DefaultKeybindings["refresh"] {
		t.Errorf("normalized Keybindings = %+v", s.Keybindings)
	}

	// SaveTo error when parent path is a regular file.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveTo(filepath.Join(blocker, "settings.json"), Default()); err == nil {
		t.Errorf("SaveTo under a regular file succeeded, want error")
	}
}
