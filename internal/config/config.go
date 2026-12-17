package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	DefaultWindowWidth  = 1100
	DefaultWindowHeight = 720
	DefaultSidebarWidth = 220

	MinWindowWidth       = 320
	MinWindowHeight      = 240
	MinSidebarWidth      = 120
	DefaultTrailingWidth = 35

	DefaultSearchDepth = 5
	MinSearchDepth     = 1
	MaxSearchDepth     = 50
)

// Theme values stored in settings.json under ui.theme.
// An empty string follows the desktop system theme.
const (
	ThemeSystem = ""
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Column alignment values stored in settings.json under view.column_alignments.
const (
	AlignLeft  = "left"
	AlignRight = "right"
)

// CustomActionTarget values stored in settings.json under custom_actions[].target.
const (
	CustomActionAll     = "all"
	CustomActionFiles   = "files"
	CustomActionFolders = "folders"
)

// CustomAction defines a user-configured command shown in the right-click context menu.
type CustomAction struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Target  string `json:"target,omitempty"`
}

// DefaultKeybindings maps every action that can have a keyboard shortcut to its
// default shortcut in Qt's portable text format ("" leaves an action unbound).
var DefaultKeybindings = map[string]string{
	"back":          "Alt+Left",
	"forward":       "Alt+Right",
	"up":            "Alt+Up",
	"edit_path":     "Ctrl+L",
	"refresh":       "F5",
	"new":           "Ctrl+Shift+N",
	"new_file":      "",
	"copy":          "Ctrl+C",
	"cut":           "Ctrl+X",
	"paste":         "Ctrl+V",
	"rename":        "F2",
	"trash":         "Del",
	"undo":          "Ctrl+Z",
	"properties":    "Alt+Return",
	"search":        "Ctrl+F",
	"toggle_hidden": "Ctrl+H",
	"settings":      "Ctrl+,",
	"quit":          "Ctrl+Q",
}

// Settings holds persistent user preferences stored in ~/.config/fml/settings.json.
type Settings struct {
	Window        WindowSettings    `json:"window"`
	View          ViewSettings      `json:"view"`
	UI            UISettings        `json:"ui"`
	Search        SearchSettings    `json:"search"`
	CustomActions []CustomAction    `json:"custom_actions"`
	Keybindings   map[string]string `json:"keybindings"`
}

// SearchSettings stores recursive search preferences.
type SearchSettings struct {
	MaxDepth int `json:"max_depth"`
}

// UISettings stores user interface preferences.
type UISettings struct {
	Theme string `json:"theme,omitempty"`
}

// WindowSettings stores main window geometry and layout sizes.
type WindowSettings struct {
	Width        int `json:"width"`
	Height       int `json:"height"`
	SidebarWidth int `json:"sidebar_width"`
}

// ViewSettings stores list view preferences.
type ViewSettings struct {
	ShowHidden       bool              `json:"show_hidden"`
	ShowFolderSizes  bool              `json:"show_folder_sizes"`
	SizeFormat       string            `json:"size_format"`
	DateFormat       string            `json:"date_format"`
	SortColumn       string            `json:"sort_column"`
	SortOrder        string            `json:"sort_order"`
	FoldersFirst     bool              `json:"folders_first"`
	Columns          []string          `json:"columns"`
	ColumnWidths     map[string]int    `json:"column_widths"`
	ColumnAlignments map[string]string `json:"column_alignments,omitempty"`
}

// DefaultColumnAlignment returns the default horizontal alignment for a column key.
func DefaultColumnAlignment(col string) string {
	if col == "size" {
		return AlignRight
	}
	return AlignLeft
}

// ColumnAlignment returns the normalized alignment (AlignLeft or AlignRight) for col.
func (v ViewSettings) ColumnAlignment(col string) string {
	if v.ColumnAlignments != nil {
		switch v.ColumnAlignments[col] {
		case AlignLeft, AlignRight:
			return v.ColumnAlignments[col]
		}
	}
	return DefaultColumnAlignment(col)
}

// Default returns a Settings struct populated with sane initial values.
func Default() Settings {
	return Settings{
		Window: WindowSettings{
			Width:        DefaultWindowWidth,
			Height:       DefaultWindowHeight,
			SidebarWidth: DefaultSidebarWidth,
		},
		View: ViewSettings{
			ShowHidden:      false,
			ShowFolderSizes: false,
			SizeFormat:      DefaultSizeFormat,
			DateFormat:      DefaultDateFormat,
			SortColumn:      "name",
			SortOrder:       "asc",
			FoldersFirst:    true,
			Columns:         []string{"name", "size", "modified"},
			ColumnWidths: map[string]int{
				"name":     420,
				"size":     100,
				"modified": 180,
				"trailing": DefaultTrailingWidth,
			},
			ColumnAlignments: map[string]string{
				"size":        AlignRight,
				"modified":    AlignLeft,
				"permissions": AlignLeft,
			},
		},
		UI: UISettings{
			Theme: ThemeSystem,
		},
		Search: SearchSettings{
			MaxDepth: DefaultSearchDepth,
		},
		CustomActions: []CustomAction{
			{
				Name:    "Compress to ZIP",
				Command: "ark --changetofirstpath --add --autofilename zip %F",
				Target:  CustomActionAll,
			},
		},
		Keybindings: maps.Clone(DefaultKeybindings),
	}
}

// DefaultPath returns $XDG_CONFIG_HOME/fml/settings.json (defaulting to ~/.config/fml/settings.json).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fml", "settings.json"), nil
}

// Load reads settings from DefaultPath. If the file does not exist, Default() is returned with nil error.
func Load() (Settings, error) {
	path, err := DefaultPath()
	if err != nil {
		return Default(), err
	}
	return LoadFrom(path)
}

// LoadFrom reads settings from path. Missing files return Default() with nil error.
func LoadFrom(path string) (Settings, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Default(), err
	}
	cfg.normalize()
	return cfg, nil
}

// Save writes settings to DefaultPath atomically.
func Save(cfg Settings) error {
	path, err := DefaultPath()
	if err != nil {
		return err
	}
	return SaveTo(path, cfg)
}

// SaveTo writes settings as formatted JSON to path atomically.
func SaveTo(path string, cfg Settings) error {
	cfg.normalize()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (s *Settings) normalize() {
	def := Default()
	if s.Window.Width < MinWindowWidth {
		s.Window.Width = def.Window.Width
	}
	if s.Window.Height < MinWindowHeight {
		s.Window.Height = def.Window.Height
	}
	if s.Window.SidebarWidth < MinSidebarWidth {
		s.Window.SidebarWidth = def.Window.SidebarWidth
	}
	switch s.View.SizeFormat {
	case SizeFormatIEC, SizeFormatSI, SizeFormatJEDEC, SizeFormatBytes:
	default:
		s.View.SizeFormat = def.View.SizeFormat
	}
	s.View.DateFormat = MigrateLegacyDateFormat(s.View.DateFormat)
	if s.View.DateFormat == "" {
		s.View.DateFormat = def.View.DateFormat
	}
	switch s.View.SortColumn {
	case "name", "size", "modified", "type", "permissions", "owner", "group":
	default:
		s.View.SortColumn = def.View.SortColumn
	}
	switch s.View.SortOrder {
	case "asc", "desc":
	default:
		s.View.SortOrder = def.View.SortOrder
	}
	if len(s.View.Columns) == 0 {
		s.View.Columns = def.View.Columns
	} else {
		seen := make(map[string]bool, len(s.View.Columns)+1)
		cleaned := make([]string, 0, len(s.View.Columns)+1)
		hasName := false
		for _, c := range s.View.Columns {
			switch c {
			case "name", "size", "modified", "permissions", "type", "owner", "group":
				if !seen[c] {
					seen[c] = true
					cleaned = append(cleaned, c)
					if c == "name" {
						hasName = true
					}
				}
			}
		}
		if !hasName {
			cleaned = append([]string{"name"}, cleaned...)
		}
		s.View.Columns = cleaned
	}
	if s.View.ColumnWidths == nil {
		s.View.ColumnWidths = def.View.ColumnWidths
	}
	s.View.ColumnWidths["trailing"] = DefaultTrailingWidth
	if s.View.ColumnAlignments == nil {
		s.View.ColumnAlignments = make(map[string]string, len(def.View.ColumnAlignments))
	}
	for _, col := range []string{"size", "modified", "permissions"} {
		switch s.View.ColumnAlignments[col] {
		case AlignLeft, AlignRight:
		default:
			s.View.ColumnAlignments[col] = DefaultColumnAlignment(col)
		}
	}
	switch s.UI.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.UI.Theme = def.UI.Theme
	}
	if s.Search.MaxDepth <= 0 {
		s.Search.MaxDepth = def.Search.MaxDepth
	}
	if s.Search.MaxDepth < MinSearchDepth {
		s.Search.MaxDepth = MinSearchDepth
	}
	if s.Search.MaxDepth > MaxSearchDepth {
		s.Search.MaxDepth = MaxSearchDepth
	}
	if s.CustomActions == nil {
		s.CustomActions = []CustomAction{}
	}
	if len(s.CustomActions) > 0 {
		cleaned := make([]CustomAction, 0, len(s.CustomActions))
		for _, act := range s.CustomActions {
			act.Name = strings.TrimSpace(act.Name)
			act.Command = strings.TrimSpace(act.Command)
			if act.Name == "" || act.Command == "" {
				continue
			}
			switch act.Target {
			case CustomActionAll, CustomActionFiles, CustomActionFolders:
			default:
				act.Target = CustomActionAll
			}
			cleaned = append(cleaned, act)
		}
		s.CustomActions = cleaned
	}
	if s.Keybindings == nil {
		s.Keybindings = maps.Clone(DefaultKeybindings)
	} else {
		for action := range s.Keybindings {
			if _, ok := DefaultKeybindings[action]; !ok {
				delete(s.Keybindings, action)
			}
		}
		for action, defKey := range DefaultKeybindings {
			if _, ok := s.Keybindings[action]; !ok {
				s.Keybindings[action] = defKey
			}
		}
	}
}

// normalizeShortcut puts a shortcut in the form shortcuts are compared in:
// without spaces, in lower case.
func normalizeShortcut(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, " ", ""))
}

// Clash is a shortcut that more than one action has.
type Clash struct {
	Key     string   // as the first of the actions spells it
	Actions []string // sorted
}

// String returns the clash as "Ctrl+S (copy, cut)".
func (c Clash) String() string {
	return fmt.Sprintf("%s (%s)", c.Key, strings.Join(c.Actions, ", "))
}

// Clashes returns each shortcut that more than one action has, with those
// actions, sorted by the shortcut.
func Clashes(bindings map[string]string) []Clash {
	byKey := map[string][]string{}
	for action, key := range bindings {
		if n := normalizeShortcut(key); n != "" {
			byKey[n] = append(byKey[n], action)
		}
	}
	var out []Clash
	for _, actions := range byKey {
		if len(actions) > 1 {
			slices.Sort(actions)
			out = append(out, Clash{Key: bindings[actions[0]], Actions: actions})
		}
	}
	slices.SortFunc(out, func(a, b Clash) int { return strings.Compare(a.String(), b.String()) })
	return out
}
