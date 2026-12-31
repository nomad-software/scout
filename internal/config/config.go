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
	DefaultWindowWidth  = 1065
	DefaultWindowHeight = 677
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

// AlignedColumns lists the columns whose horizontal alignment is configurable.
var AlignedColumns = []string{"size", "modified", "permissions"}

// IsValidColumn reports whether key is a recognized KDirModel column key.
func IsValidColumn(key string) bool {
	switch key {
	case "name", "size", "modified", "permissions", "type", "owner", "group":
		return true
	default:
		return false
	}
}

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

// SavedView stores a named window layout snapshot: window dimensions,
// single vs split mode, and the open directory URL for each pane.
type SavedView struct {
	Name     string `json:"name"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Split    bool   `json:"split"`
	LeftURL  string `json:"left_url"`
	RightURL string `json:"right_url,omitempty"`
	Shortcut string `json:"shortcut,omitempty"`
}

// DefaultKeybindings maps every action that can have a keyboard shortcut to its
// default shortcut in Qt's portable text format ("" leaves an action unbound).
var DefaultKeybindings = map[string]string{
	"back":           "Alt+Left",
	"forward":        "Alt+Right",
	"up":             "Alt+Up",
	"edit_path":      "Ctrl+L",
	"refresh":        "F5",
	"new":            "Ctrl+Shift+N",
	"new_file":       "",
	"copy":           "Ctrl+C",
	"cut":            "Ctrl+X",
	"paste":          "Ctrl+V",
	"rename":         "F2",
	"trash":          "Del",
	"undo":           "Ctrl+Z",
	"properties":     "Alt+Return",
	"search":         "Ctrl+F",
	"split":          "Ctrl+S",
	"views":          "",
	"switch_pane":    "F6",
	"toggle_hidden":  "Ctrl+H",
	"toggle_toolbar": "Ctrl+T",
	"settings":       "Ctrl+,",
	"quit":           "Ctrl+W",
}

// Settings holds persistent user preferences stored in ~/.config/scout/settings.json.
type Settings struct {
	Window        WindowSettings    `json:"window"`
	View          ViewSettings      `json:"view"`
	UI            UISettings        `json:"ui"`
	Search        SearchSettings    `json:"search"`
	SavedViews    []SavedView       `json:"saved_views"`
	CustomActions []CustomAction    `json:"custom_actions"`
	Keybindings   map[string]string `json:"keybindings"`
}

// SearchSettings stores recursive search preferences.
type SearchSettings struct {
	MaxDepth int `json:"max_depth"`
}

// UISettings stores user interface preferences.
type UISettings struct {
	Theme       string `json:"theme,omitempty"`
	ShowToolbar bool   `json:"show_toolbar"`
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
			Columns:         []string{"name", "size", "modified", "permissions"},
			ColumnWidths: map[string]int{
				"name":        408,
				"size":        108,
				"modified":    173,
				"permissions": 120,
				"trailing":    DefaultTrailingWidth,
			},
			ColumnAlignments: map[string]string{
				"size":        AlignRight,
				"modified":    AlignLeft,
				"permissions": AlignLeft,
			},
		},
		UI: UISettings{
			Theme:       ThemeSystem,
			ShowToolbar: true,
		},
		Search: SearchSettings{
			MaxDepth: DefaultSearchDepth,
		},
		SavedViews: []SavedView{},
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

// DefaultPath returns $XDG_CONFIG_HOME/scout/settings.json (defaulting to ~/.config/scout/settings.json).
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "scout", "settings.json"), nil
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

// SaveTo writes settings as formatted JSON to path atomically.
func SaveTo(path string, cfg Settings) error {
	// Clone reference fields so normalization never mutates the caller's maps or slices.
	cfg.View.Columns = slices.Clone(cfg.View.Columns)
	cfg.View.ColumnWidths = maps.Clone(cfg.View.ColumnWidths)
	cfg.View.ColumnAlignments = maps.Clone(cfg.View.ColumnAlignments)
	cfg.SavedViews = slices.Clone(cfg.SavedViews)
	cfg.CustomActions = slices.Clone(cfg.CustomActions)
	cfg.Keybindings = maps.Clone(cfg.Keybindings)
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
	s.View.DateFormat = strings.TrimSpace(MigrateLegacyDateFormat(strings.TrimSpace(s.View.DateFormat)))
	if s.View.DateFormat == "" {
		s.View.DateFormat = def.View.DateFormat
	}
	if !IsValidColumn(s.View.SortColumn) {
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
			if IsValidColumn(c) && !seen[c] {
				seen[c] = true
				cleaned = append(cleaned, c)
				if c == "name" {
					hasName = true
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
	} else {
		for k, w := range s.View.ColumnWidths {
			if !IsValidColumn(k) && k != "trailing" {
				delete(s.View.ColumnWidths, k)
				continue
			}
			if w <= 0 {
				if dw, ok := def.View.ColumnWidths[k]; ok {
					s.View.ColumnWidths[k] = dw
				} else {
					delete(s.View.ColumnWidths, k)
				}
			}
		}
	}
	s.View.ColumnWidths["trailing"] = DefaultTrailingWidth
	cleanAlign := make(map[string]string, len(AlignedColumns))
	for _, col := range AlignedColumns {
		align := DefaultColumnAlignment(col)
		if s.View.ColumnAlignments != nil {
			switch s.View.ColumnAlignments[col] {
			case AlignLeft, AlignRight:
				align = s.View.ColumnAlignments[col]
			}
		}
		cleanAlign[col] = align
	}
	s.View.ColumnAlignments = cleanAlign
	switch s.UI.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.UI.Theme = def.UI.Theme
	}
	if s.Search.MaxDepth < MinSearchDepth {
		s.Search.MaxDepth = def.Search.MaxDepth
	}
	if s.Search.MaxDepth > MaxSearchDepth {
		s.Search.MaxDepth = MaxSearchDepth
	}
	if s.SavedViews == nil {
		s.SavedViews = []SavedView{}
	}
	if len(s.SavedViews) > 0 {
		cleaned := make([]SavedView, 0, len(s.SavedViews))
		seen := make(map[string]bool, len(s.SavedViews))
		for _, v := range s.SavedViews {
			v.Name = strings.TrimSpace(v.Name)
			v.LeftURL = strings.TrimSpace(v.LeftURL)
			v.RightURL = strings.TrimSpace(v.RightURL)
			v.Shortcut = strings.TrimSpace(v.Shortcut)
			if v.Name == "" || v.LeftURL == "" || seen[v.Name] {
				continue
			}
			seen[v.Name] = true
			if v.Width < MinWindowWidth {
				v.Width = def.Window.Width
			}
			if v.Height < MinWindowHeight {
				v.Height = def.Window.Height
			}
			if !v.Split {
				v.RightURL = ""
			} else if v.RightURL == "" {
				v.RightURL = v.LeftURL
			}
			cleaned = append(cleaned, v)
		}
		s.SavedViews = cleaned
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

// normalizeShortcut puts a shortcut in a canonical form for clash comparison:
// whitespace stripped, lower-cased, and modifiers sorted before the key.
func normalizeShortcut(s string) string {
	compact := strings.ToLower(strings.Join(strings.Fields(s), ""))
	if compact == "" {
		return ""
	}
	// Preserve a literal "+" key (e.g. "+" or "ctrl++").
	hasTrailingPlus := strings.HasSuffix(compact, "++")
	if hasTrailingPlus {
		compact = strings.TrimSuffix(compact, "+")
	}
	parts := strings.Split(compact, "+")
	if hasTrailingPlus {
		parts = append(parts, "+")
	}
	if len(parts) <= 2 {
		return strings.Join(parts, "+")
	}
	mods := parts[:len(parts)-1]
	slices.Sort(mods)
	return strings.Join(append(mods, parts[len(parts)-1]), "+")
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
