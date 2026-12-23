package app

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/scout/internal/config"
)

// fusionStyle is the Qt style used for explicit light and dark themes so every
// palette role is honoured consistently across desktops.
const fusionStyle = "Fusion"

type themeOption struct {
	name    string
	label   string
	colours *paletteColours
}

// themes lists the selectable themes in the order shown in Settings.
var themes = []themeOption{
	{config.ThemeSystem, "Follow the system", nil},
	{config.ThemeLight, "Light", &lightColours},
	{config.ThemeDark, "Dark", &darkColours},
}

func themeIndex(name string) int {
	for i, t := range themes {
		if t.name == name {
			return i
		}
	}
	return 0
}

// systemStyle and systemIconTheme remember the desktop defaults at startup so
// switching back to "Follow the system" restores them.
var (
	systemStyle     string
	systemIconTheme string
	savedIconTheme  bool
)

func rememberSystemStyle() {
	if systemStyle == "" {
		systemStyle = qtwidgets.QApplicationStyle().Name()
	}
	if !savedIconTheme {
		systemIconTheme = qtgui.QIconThemeName()
		savedIconTheme = true
	}
}

func hasSystemIconTheme(name string) bool {
	var dirs []string
	if dataHome := os.Getenv("XDG_DATA_HOME"); dataHome != "" && filepath.IsAbs(dataHome) {
		dirs = append(dirs, filepath.Join(dataHome, "icons"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "icons"))
	}
	dataDirs := os.Getenv("XDG_DATA_DIRS")
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(dataDirs) {
		if d = strings.TrimSpace(d); d != "" {
			dirs = append(dirs, filepath.Join(d, "icons"))
		}
	}
	for _, base := range dirs {
		if info, err := os.Stat(filepath.Join(base, name)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

func isBreezeIconTheme(name string) bool {
	return name == "" || name == "breeze" || name == "Breeze_Light" || name == "breeze-dark"
}

func applyIconTheme(themeName string) {
	switch themeName {
	case config.ThemeDark:
		if isBreezeIconTheme(systemIconTheme) && hasSystemIconTheme("breeze-dark") {
			qtgui.QIconSetThemeName("breeze-dark")
		}
	case config.ThemeLight:
		if isBreezeIconTheme(systemIconTheme) && hasSystemIconTheme("breeze") {
			qtgui.QIconSetThemeName("breeze")
		}
	default:
		qtgui.QIconSetThemeName(systemIconTheme)
	}
}

// useThemeStyle installs Fusion wrapped in themeStyle so checkbox outlines
// remain crisp in both light and dark themes.
func useThemeStyle() {
	s := &themeStyle{}
	qtwidgets.NewQProxyStyleWithKeyWith(s, fusionStyle)
	qtwidgets.QApplicationSetStyle(s)
}

type themeStyle struct {
	qtwidgets.QProxyStyleBase
}

func (s *themeStyle) DrawPrimitive(element qtwidgets.QStylePrimitiveElement, option *qtwidgets.QStyleOption, painter *qtgui.QPainter, widget *qtwidgets.QWidget) {
	s.Super().DrawPrimitive(element, option, painter, widget)
	focus := qtwidgets.QStyleState_HasFocus | qtwidgets.QStyleState_KeyboardFocusChange
	if element == qtwidgets.QStylePE_IndicatorCheckBox && option.State()&focus != focus {
		edgeCheckBox(option, painter)
	}
}

func edgeCheckBox(option *qtwidgets.QStyleOption, painter *qtgui.QPainter) {
	palette := option.Palette()
	defer palette.Delete()
	text, base := palette.Color(qtgui.QPaletteText), palette.Color(qtgui.QPaletteBase)
	edge := qtgui.RGB(
		uint8((int(text.R)+int(base.R))/2),
		uint8((int(text.G)+int(base.G))/2),
		uint8((int(text.B)+int(base.B))/2),
	)
	r := option.Rect()
	rect := qtcore.QRectF{
		X:      float64(r.X),
		Y:      float64(r.Y),
		Width:  float64(r.Width - 1),
		Height: float64(r.Height - 1),
	}
	painter.Save()
	painter.SetRenderHintFull(qtgui.QPainterAntialiasing, false)
	painter.SetPenColor(edge)
	painter.SetBrushStyle(qtcore.NoBrush)
	painter.DrawRectF(rect)
	painter.Restore()
}

// applyTheme puts the named theme into effect across all open and future windows.
// Light and dark themes use Fusion with a complete palette; following the system
// restores the desktop's style and dynamic palette.
func applyTheme(name string) {
	rememberSystemStyle()
	t := themes[themeIndex(name)]
	var p *qtgui.QPalette
	if t.colours != nil {
		useThemeStyle()
		p = makePalette(*t.colours)
	} else {
		qtwidgets.QApplicationSetStyleName(systemStyle)
		p = qtgui.NewQPalette()
	}
	qtwidgets.QApplicationSetPalette(p)
	p.Delete()
	applyIconTheme(name)
}

type paletteColours struct {
	roles    map[qtgui.QPaletteColorRole]string
	disabled map[qtgui.QPaletteColorRole]string
}

var (
	lightColours = paletteColours{
		roles: map[qtgui.QPaletteColorRole]string{
			qtgui.QPaletteWindow:          "#efefef",
			qtgui.QPaletteWindowText:      "#1a1a1a",
			qtgui.QPaletteBase:            "#ffffff",
			qtgui.QPaletteAlternateBase:   "#f5f5f5",
			qtgui.QPaletteText:            "#1a1a1a",
			qtgui.QPalettePlaceholderText: "#808080",
			qtgui.QPaletteButton:          "#efefef",
			qtgui.QPaletteButtonText:      "#1a1a1a",
			qtgui.QPaletteBrightText:      "#ffffff",
			qtgui.QPaletteToolTipBase:     "#ffffdc",
			qtgui.QPaletteToolTipText:     "#1a1a1a",
			qtgui.QPaletteHighlight:       "#308cc6",
			qtgui.QPaletteHighlightedText: "#ffffff",
			qtgui.QPaletteLink:            "#0b57d0",
			qtgui.QPaletteLinkVisited:     "#6a1b9a",
			qtgui.QPaletteLight:           "#ffffff",
			qtgui.QPaletteMidlight:        "#e3e3e3",
			qtgui.QPaletteMid:             "#b8b8b8",
			qtgui.QPaletteDark:            "#9f9f9f",
			qtgui.QPaletteShadow:          "#767676",
		},
		disabled: map[qtgui.QPaletteColorRole]string{
			qtgui.QPaletteWindowText:      "#a0a0a0",
			qtgui.QPaletteText:            "#a0a0a0",
			qtgui.QPaletteButtonText:      "#a0a0a0",
			qtgui.QPaletteHighlight:       "#919191",
			qtgui.QPaletteHighlightedText: "#ffffff",
		},
	}
	darkColours = paletteColours{
		roles: map[qtgui.QPaletteColorRole]string{
			qtgui.QPaletteWindow:          "#2d2d2d",
			qtgui.QPaletteWindowText:      "#e6e6e6",
			qtgui.QPaletteBase:            "#1e1e1e",
			qtgui.QPaletteAlternateBase:   "#262626",
			qtgui.QPaletteText:            "#e6e6e6",
			qtgui.QPalettePlaceholderText: "#8c8c8c",
			qtgui.QPaletteButton:          "#353535",
			qtgui.QPaletteButtonText:      "#e6e6e6",
			qtgui.QPaletteBrightText:      "#ff6060",
			qtgui.QPaletteToolTipBase:     "#353535",
			qtgui.QPaletteToolTipText:     "#e6e6e6",
			qtgui.QPaletteHighlight:       "#2f6fb5",
			qtgui.QPaletteHighlightedText: "#ffffff",
			qtgui.QPaletteLink:            "#6aa9ff",
			qtgui.QPaletteLinkVisited:     "#b48cff",
			qtgui.QPaletteLight:           "#4a4a4a",
			qtgui.QPaletteMidlight:        "#3e3e3e",
			qtgui.QPaletteMid:             "#262626",
			qtgui.QPaletteDark:            "#1a1a1a",
			qtgui.QPaletteShadow:          "#101010",
		},
		disabled: map[qtgui.QPaletteColorRole]string{
			qtgui.QPaletteWindowText:      "#7a7a7a",
			qtgui.QPaletteText:            "#7a7a7a",
			qtgui.QPaletteButtonText:      "#7a7a7a",
			qtgui.QPaletteHighlight:       "#4a4a4a",
			qtgui.QPaletteHighlightedText: "#b0b0b0",
		},
	}
)

func parseHexColour(hex string) qtgui.QColor {
	c, err := qtgui.ParseColor(hex)
	if err != nil {
		return qtgui.QColor{}
	}
	return c
}

func makePalette(cs paletteColours) *qtgui.QPalette {
	p := qtgui.NewQPalette()
	for role, hex := range cs.roles {
		p.SetColor(role, parseHexColour(hex))
	}
	for role, hex := range cs.disabled {
		p.SetGroupColor(qtgui.QPaletteDisabled, role, parseHexColour(hex))
	}
	return p
}
