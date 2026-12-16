package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const (
	DefaultWindowWidth  = 1100
	DefaultWindowHeight = 720
	DefaultSidebarWidth = 220

	MinWindowWidth  = 320
	MinWindowHeight = 240
	MinSidebarWidth = 120
)

// Settings holds persistent user preferences stored in ~/.config/fml/settings.json.
type Settings struct {
	Window WindowSettings `json:"window"`
	View   ViewSettings   `json:"view"`
}

// WindowSettings stores main window geometry and layout sizes.
type WindowSettings struct {
	Width          int `json:"width"`
	Height         int `json:"height"`
	SidebarWidth   int `json:"sidebar_width"`
	SettingsWidth  int `json:"settings_width,omitempty"`
	SettingsHeight int `json:"settings_height,omitempty"`
}

// ViewSettings stores list view preferences.
type ViewSettings struct {
	ShowHidden      bool           `json:"show_hidden"`
	ShowFolderSizes bool           `json:"show_folder_sizes"`
	SizeFormat      string         `json:"size_format"`
	DateFormat      string         `json:"date_format"`
	SortColumn      string         `json:"sort_column"`
	SortOrder       string         `json:"sort_order"`
	FoldersFirst    bool           `json:"folders_first"`
	Columns         []string       `json:"columns"`
	ColumnWidths    map[string]int `json:"column_widths"`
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
				"trailing": 20,
			},
		},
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
	}
	if s.View.ColumnWidths == nil {
		s.View.ColumnWidths = def.View.ColumnWidths
	}
}
