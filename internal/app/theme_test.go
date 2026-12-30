package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

func appWindowColour() string {
	pal := qtgui.QGuiApplicationPalette()
	defer pal.Delete()
	return pal.GroupColor(qtgui.QPaletteActive, qtgui.QPaletteWindow).Name()
}

func styleBaseName(style *qtwidgets.QStyle) string {
	if style.Inherits("QProxyStyle") {
		return qtwidgets.QProxyStyleCast(style).BaseStyle().Name()
	}
	return style.Name()
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func checkBoxEdgeContrast() int {
	box := qtwidgets.NewQCheckBoxWithText("Ticked", nil)
	defer box.Delete()
	box.AdjustSize()
	pixmap := box.Grab()
	defer pixmap.Delete()
	img := pixmap.ToImage()
	defer img.Delete()

	pal := qtgui.QGuiApplicationPalette()
	base := pal.GroupColor(qtgui.QPaletteActive, qtgui.QPaletteBase).Lightness()
	pal.Delete()

	width := box.Style().PixelMetricFull(qtwidgets.QStylePM_IndicatorWidth, nil, box.AsQWidget())
	most := 0
	for y := range img.Height() {
		for x := range width {
			most = max(most, absInt(img.PixelColor(x, y).Lightness()-base))
		}
	}
	return most
}

func TestCheckBoxEdgesInLightAndDarkThemes(t *testing.T) {
	qutetest.Run(t, func() {
		defer applyTheme(config.ThemeSystem)
		for _, theme := range []string{config.ThemeLight, config.ThemeDark} {
			applyTheme(theme)
			if got := checkBoxEdgeContrast(); got < 80 {
				t.Errorf("%s theme: checkbox outline contrast = %d/255, want >= 80", theme, got)
			}
		}
	})
}

func TestThemesAreWhole(t *testing.T) {
	roles := []qtgui.QPaletteColorRole{
		qtgui.QPaletteWindow, qtgui.QPaletteWindowText, qtgui.QPaletteBase, qtgui.QPaletteAlternateBase,
		qtgui.QPaletteText, qtgui.QPalettePlaceholderText, qtgui.QPaletteButton, qtgui.QPaletteButtonText,
		qtgui.QPaletteBrightText, qtgui.QPaletteToolTipBase, qtgui.QPaletteToolTipText, qtgui.QPaletteHighlight,
		qtgui.QPaletteHighlightedText, qtgui.QPaletteLink, qtgui.QPaletteLinkVisited,
		qtgui.QPaletteLight, qtgui.QPaletteMidlight, qtgui.QPaletteMid, qtgui.QPaletteDark, qtgui.QPaletteShadow,
	}

	for name, cs := range map[string]paletteColours{"light": lightColours, "dark": darkColours} {
		for _, role := range roles {
			if _, ok := cs.roles[role]; !ok {
				t.Errorf("%s palette missing role %d", name, role)
			}
		}
		for _, pair := range [][2]qtgui.QPaletteColorRole{
			{qtgui.QPaletteWindow, qtgui.QPaletteWindowText},
			{qtgui.QPaletteBase, qtgui.QPaletteText},
			{qtgui.QPaletteButton, qtgui.QPaletteButtonText},
		} {
			back := parseHexColour(cs.roles[pair[0]]).Lightness()
			text := parseHexColour(cs.roles[pair[1]]).Lightness()
			if light := back > 128; light != (name == "light") {
				t.Errorf("%s: background %s has lightness %d", name, cs.roles[pair[0]], back)
			}
			if d := absInt(back - text); d < 128 {
				t.Errorf("%s: text %s does not contrast with background %s (diff=%d)", name, cs.roles[pair[1]], cs.roles[pair[0]], d)
			}
		}
	}
}

func TestThemeSwitchingAndSettingsTab(t *testing.T) {
	root := makeFixtureDir(t)
	cfgPath := filepath.Join(t.TempDir(), "settings.json")
	shotDir := os.Getenv("SCOUT_THEME_SHOT_DIR")

	qutetest.Run(t, func() {
		attachKIO()
		defer applyTheme(config.ThemeSystem)

		systemWindow := appWindowColour()
		rememberSystemStyle()

		w := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		w.Show()
		if !waitUntil(func() bool { return w.Tree().RowCount() == 3 }, 5*time.Second) {
			t.Errorf("expected 3 rows, got %d", w.Tree().RowCount())
			w.Delete()
			return
		}

		// Verify tab order (General, Columns, Actions, Views, User interface, Keyboard Shortcuts) and default theme.
		s := w.newSettingsDialog()
		if s.tabs.Count() != 6 || s.tabs.TabText(1) != "Columns" || s.tabs.TabText(2) != "Actions" || s.tabs.TabText(3) != "Views" || s.tabs.TabText(4) != "User interface" || s.tabs.TabText(5) != "Keyboard Shortcuts" {
			t.Errorf("tabs = %d (%q, %q, %q, %q, %q, %q), want 6 (General, Columns, Actions, Views, User interface, Keyboard Shortcuts)",
				s.tabs.Count(), s.tabs.TabText(0), s.tabs.TabText(1), s.tabs.TabText(2), s.tabs.TabText(3), s.tabs.TabText(4), s.tabs.TabText(5))
		}
		if !s.tabs.Widget(4).IsAncestorOf(s.theme.AsQWidget()) {
			t.Errorf("theme combo box is not inside the User interface tab")
		}
		if s.theme.Count() != len(themes) || s.theme.CurrentText() != "Follow the system" {
			t.Errorf("theme = %q (count=%d), want %q (count=%d)", s.theme.CurrentText(), s.theme.Count(), "Follow the system", len(themes))
		}

		// Switch to Dark theme via Settings dialog and verify immediate effect + persistence.
		s.theme.SetCurrentIndex(themeIndex(config.ThemeDark))
		if !s.apply() {
			t.Errorf("apply() failed for Dark theme")
		}
		qutetest.Wait(40)

		if got := styleBaseName(qtwidgets.QApplicationStyle()); got != "fusion" {
			t.Errorf("dark style = %q, want fusion", got)
		}
		if got := appWindowColour(); got != darkColours.roles[qtgui.QPaletteWindow] {
			t.Errorf("dark window colour = %s, want %s", got, darkColours.roles[qtgui.QPaletteWindow])
		}
		// Verify PathBar updated its breadcrumb background to Dark AlternateBase.
		pbPal := w.activePane.pathBar.Widget().Palette()
		gotPB := pbPal.Color(qtgui.QPaletteBase).Name()
		pbPal.Delete()
		if gotPB != darkColours.roles[qtgui.QPaletteAlternateBase] {
			t.Errorf("dark pathBar Base = %s, want AlternateBase %s", gotPB, darkColours.roles[qtgui.QPaletteAlternateBase])
		}
		if saved, err := config.LoadFrom(cfgPath); err != nil || saved.UI.Theme != config.ThemeDark {
			t.Errorf("saved theme = %q (err=%v), want %q", saved.UI.Theme, err, config.ThemeDark)
		}

		if shotDir != "" {
			_ = qute.SaveScreenshot(w.QMainWindow(), filepath.Join(shotDir, "window_dark.png"))
			s.tabs.SetCurrentIndex(4)
			s.dlg.Show()
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_ui_dark.png"))
			s.tabs.SetCurrentIndex(2)
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_actions_dark.png"))
		}

		// Switch to Light theme via Settings dialog.
		s.theme.SetCurrentIndex(themeIndex(config.ThemeLight))
		if !s.apply() {
			t.Errorf("apply() failed for Light theme")
		}
		qutetest.Wait(40)

		if got := appWindowColour(); got != lightColours.roles[qtgui.QPaletteWindow] {
			t.Errorf("light window colour = %s, want %s", got, lightColours.roles[qtgui.QPaletteWindow])
		}
		pbPal = w.activePane.pathBar.Widget().Palette()
		gotPB = pbPal.Color(qtgui.QPaletteBase).Name()
		pbPal.Delete()
		if gotPB != lightColours.roles[qtgui.QPaletteAlternateBase] {
			t.Errorf("light pathBar Base = %s, want AlternateBase %s", gotPB, lightColours.roles[qtgui.QPaletteAlternateBase])
		}

		if shotDir != "" {
			_ = qute.SaveScreenshot(w.QMainWindow(), filepath.Join(shotDir, "window_light.png"))
			s.tabs.SetCurrentIndex(4)
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_ui_light.png"))
			s.tabs.SetCurrentIndex(2)
			qutetest.Wait(40)
			_ = qute.SaveScreenshot(s.dlg, filepath.Join(shotDir, "settings_actions_light.png"))
		}

		// Switch back to Follow the system and verify original style/colour restored.
		s.theme.SetCurrentIndex(themeIndex(config.ThemeSystem))
		if !s.apply() {
			t.Errorf("apply() failed for System theme")
		}
		qutetest.Wait(40)

		if got := qtwidgets.QApplicationStyle().Name(); got != systemStyle {
			t.Errorf("system style = %q, want %q", got, systemStyle)
		}
		if got := appWindowColour(); got != systemWindow {
			t.Errorf("system window colour = %s, want %s", got, systemWindow)
		}

		if shotDir != "" {
			_ = qute.SaveScreenshot(w.QMainWindow(), filepath.Join(shotDir, "window_system.png"))
		}

		// Save Dark theme again and verify a fresh MainWindow starts in Dark theme.
		s.theme.SetCurrentIndex(themeIndex(config.ThemeDark))
		if !s.apply() {
			t.Errorf("apply() failed for Dark persistence check")
		}
		s.dlg.Delete()
		w.Delete()

		applyTheme(config.ThemeSystem)
		w2 := NewWindow(Options{
			StartURL:   root,
			ConfigPath: cfgPath,
		})
		defer w2.Delete()
		w2.Show()
		qutetest.Wait(40)

		if got := appWindowColour(); got != darkColours.roles[qtgui.QPaletteWindow] {
			t.Errorf("reopened dark window colour = %s, want %s", got, darkColours.roles[qtgui.QPaletteWindow])
		}
		s2 := w2.newSettingsDialog()
		defer s2.dlg.Delete()
		if s2.theme.CurrentText() != "Dark" {
			t.Errorf("reopened settings dialog theme = %q, want %q", s2.theme.CurrentText(), "Dark")
		}
	})
}

func TestApplyIconThemeSwitchesSymmetrically(t *testing.T) {
	qutetest.Run(t, func() {
		rememberSystemStyle()
		origSys := systemIconTheme
		origActive := qtgui.QIconThemeName()
		defer func() {
			systemIconTheme = origSys
			qtgui.QIconSetThemeName(origActive)
		}()

		if !hasSystemIconTheme("breeze") || !hasSystemIconTheme("breeze-dark") {
			t.Skip("breeze / breeze-dark icon themes not installed")
		}

		// Starting from a breeze-dark system desktop, switching Light -> Dark must
		// move breeze -> breeze-dark rather than getting stuck on breeze.
		systemIconTheme = "breeze-dark"
		applyIconTheme(config.ThemeLight)
		if got := qtgui.QIconThemeName(); got != "breeze" {
			t.Errorf("Light from breeze-dark = %q, want breeze", got)
		}
		applyIconTheme(config.ThemeDark)
		if got := qtgui.QIconThemeName(); got != "breeze-dark" {
			t.Errorf("Dark after Light from breeze-dark = %q, want breeze-dark", got)
		}
		applyIconTheme(config.ThemeSystem)
		if got := qtgui.QIconThemeName(); got != "breeze-dark" {
			t.Errorf("System restore = %q, want breeze-dark", got)
		}

		// Starting from a breeze light desktop, switching Dark -> Light -> System works too.
		systemIconTheme = "breeze"
		applyIconTheme(config.ThemeDark)
		if got := qtgui.QIconThemeName(); got != "breeze-dark" {
			t.Errorf("Dark from breeze = %q, want breeze-dark", got)
		}
		applyIconTheme(config.ThemeLight)
		if got := qtgui.QIconThemeName(); got != "breeze" {
			t.Errorf("Light after Dark from breeze = %q, want breeze", got)
		}
		applyIconTheme(config.ThemeSystem)
		if got := qtgui.QIconThemeName(); got != "breeze" {
			t.Errorf("System restore = %q, want breeze", got)
		}
	})
}

func TestToolbarIconEngineEdgeCases(t *testing.T) {
	qutetest.Run(t, func() {
		// Missing icon returns a null QIcon cleanly.
		missing := toolbarIcon("nonexistent-icon-name")
		if !missing.IsNull() {
			t.Errorf("toolbarIcon(missing) should be null")
		}
		missing.Delete()

		// Valid SVG icon renders non-null pixmap, guards 0x0 size, and clones cleanly.
		ic := toolbarIcon("search")
		defer ic.Delete()
		if ic.IsNull() {
			t.Fatalf("toolbarIcon(search) returned null icon")
		}
		pm := ic.Pixmap(qtcore.QSize{Width: 24, Height: 24})
		if pm.IsNull() || pm.Width() != 24 || pm.Height() != 24 {
			t.Errorf("icon pixmap = (%v, %dx%d), want 24x24", pm.IsNull(), pm.Width(), pm.Height())
		}
		pm.Delete()

		zeroPM := ic.Pixmap(qtcore.QSize{Width: 0, Height: 0})
		if !zeroPM.IsNull() {
			t.Errorf("0x0 icon pixmap should be null")
		}
		zeroPM.Delete()

		// Disabled mode colour preserves alpha channel as opacity.
		origPal := qtgui.QGuiApplicationPalette()
		pal := qtgui.QGuiApplicationPalette()
		defer func() {
			qtwidgets.QApplicationSetPalette(origPal)
			origPal.Delete()
			pal.Delete()
		}()
		semi := qtgui.QColor{R: 20, G: 30, B: 40, A: 128}
		pal.SetGroupColor(qtgui.QPaletteDisabled, qtgui.QPaletteWindowText, semi)
		qtwidgets.QApplicationSetPalette(pal)
		col, op := iconColour(qtgui.QIconDisabled)
		if col != "#141e28" || op < 0.49 || op > 0.51 {
			t.Errorf("iconColour(Disabled) = (%q, %.2f), want (#141e28, ~0.50)", col, op)
		}

		// Direct iconEngine Paint and Clone coverage, plus invalid hex fallback.
		img := qtgui.NewQImageWithSize(qtcore.QSize{Width: 24, Height: 24}, qtgui.QImageFormat_ARGB32_Premultiplied)
		defer img.Delete()
		img.FillColor(qtgui.QColor{})
		p := qtgui.NewQPainterOn(img)
		ic.Paint(p, qtcore.QRect{Width: 24, Height: 24})
		p.End()
		p.Delete()

		eng := newIconEngine("search", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8" stroke="currentColor"/></svg>`))
		cloned := eng.Clone()
		if cloned == nil {
			t.Errorf("iconEngine.Clone() returned nil")
		} else {
			cloned.Delete()
		}
		eng.Delete()

		if bad := parseHexColour("not-a-color"); bad != (qtgui.QColor{}) {
			t.Errorf("parseHexColour(invalid) = %+v, want zero QColor", bad)
		}
	})
}
