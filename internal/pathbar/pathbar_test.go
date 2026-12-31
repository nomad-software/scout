package pathbar

import (
	"testing"

	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

func TestMain(m *testing.M) {
	qutetest.TestMain(m)
}

func TestSegmentsLocalPaths(t *testing.T) {
	tests := []struct {
		in   string
		want []Segment
	}{
		{
			in: "file:///",
			want: []Segment{
				{Label: "/", URL: "file:///"},
			},
		},
		{
			in: "file:///home/gary/Projects",
			want: []Segment{
				{Label: "/", URL: "file:///"},
				{Label: "home", URL: "file:///home"},
				{Label: "gary", URL: "file:///home/gary"},
				{Label: "Projects", URL: "file:///home/gary/Projects"},
			},
		},
		{
			in: "trash:/",
			want: []Segment{
				{Label: "trash:/", URL: "trash:/"},
			},
		},
		{
			in: "sftp://gary@server/var/log",
			want: []Segment{
				{Label: "sftp://gary@server/", URL: "sftp://gary@server/"},
				{Label: "var", URL: "sftp://gary@server/var"},
				{Label: "log", URL: "sftp://gary@server/var/log"},
			},
		},
		{
			in: "smb://nas/media",
			want: []Segment{
				{Label: "smb://nas/", URL: "smb://nas/"},
				{Label: "media", URL: "smb://nas/media"},
			},
		},
		{
			in: "sftp://nas/var/log?foo=1#frag",
			want: []Segment{
				{Label: "sftp://nas/", URL: "sftp://nas/"},
				{Label: "var", URL: "sftp://nas/var"},
				{Label: "log", URL: "sftp://nas/var/log"},
			},
		},
		{
			in: "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1",
			want: []Segment{
				{
					Label: "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1",
					URL:   "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1",
				},
			},
		},
		{
			in: "mtp:/",
			want: []Segment{
				{Label: "mtp:/", URL: "mtp:/"},
			},
		},
		{
			in: "mtp:/Pixel 8/Internal shared storage",
			want: []Segment{
				{Label: "mtp:/", URL: "mtp:/"},
				{Label: "Pixel 8", URL: "mtp:/Pixel%208"},
				{Label: "Internal shared storage", URL: "mtp:/Pixel%208/Internal%20shared%20storage"},
			},
		},
		{
			in: "file:///tmp/TV Shows (2025)/Gary's Picks!",
			want: []Segment{
				{Label: "/", URL: "file:///"},
				{Label: "tmp", URL: "file:///tmp"},
				{Label: "TV Shows (2025)", URL: "file:///tmp/TV%20Shows%20(2025)"},
				{Label: "Gary's Picks!", URL: "file:///tmp/TV%20Shows%20(2025)/Gary's%20Picks!"},
			},
		},
	}

	for _, tc := range tests {
		got := Segments(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("Segments(%q) len = %d (%+v), want %d (%+v)", tc.in, len(got), got, len(tc.want), tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("Segments(%q)[%d] = %+v, want %+v", tc.in, i, got[i], tc.want[i])
			}
		}
	}
}

func TestEditableText(t *testing.T) {
	if got := EditableText("file:///home/gary/foo"); got != "/home/gary/foo" {
		t.Errorf("EditableText(file) = %q, want /home/gary/foo", got)
	}
	if got := EditableText("file:///"); got != "/" {
		t.Errorf("EditableText(root) = %q, want /", got)
	}
	if got := EditableText("trash:/"); got != "trash:/" {
		t.Errorf("EditableText(trash) = %q, want trash:/", got)
	}
	udi := "mtp:udi=/org/kde/solid/udev/sys/devices/pci0000:00/0000:00:14.0/usb1/1-1"
	if got := EditableText(udi); got != udi {
		t.Errorf("EditableText(mtp udi) = %q, want %q", got, udi)
	}
}

func TestBreadcrumbButtonGeometry(t *testing.T) {
	qutetest.Run(t, func() {
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(420, 90)
		lay := qtwidgets.NewQVBoxLayout(win)
		lay.SetContentsMargins(qtcore.QMargins{Left: 10, Top: 10, Right: 10, Bottom: 10})

		pb := New(win, nil)
		pb.SetURL("file:///home/gary")
		lay.AddWidget(pb.Widget())
		win.Show()
		qutetest.Wait(20)

		scrollG := pb.scroll.Geometry()
		editH := pb.edit.Height()
		topClear := scrollG.Y
		botClear := editH - (scrollG.Y + scrollG.Height)
		if topClear < 2 || botClear < 2 {
			t.Errorf("scroll clearance inside QLineEdit: top=%d bottom=%d (editH=%d scroll=%+v), want >=2 each",
				topClear, botClear, editH, scrollG)
		}

		vpH := pb.scroll.Viewport().Height()
		var rootBtn, homeBtn, garyBtn *qtwidgets.QToolButton
		var sepLbl *qtwidgets.QLabel
		for _, child := range pb.scroll.Widget().Children() {
			if btn := qtwidgets.QToolButtonCast(child); btn != nil {
				if btn.Height() > vpH {
					t.Errorf("segment %q height=%d > viewport height=%d (will clip hover border)",
						btn.Text(), btn.Height(), vpH)
				}
				switch btn.Text() {
				case "/":
					rootBtn = btn
				case "home":
					homeBtn = btn
				case "gary":
					garyBtn = btn
				}
			}
			if lbl := qtwidgets.QLabelCast(child); lbl != nil && lbl.Text() == "/" {
				sepLbl = lbl
			}
		}

		if rootBtn == nil || homeBtn == nil || sepLbl == nil || garyBtn == nil {
			t.Fatalf("missing expected breadcrumb widgets (root=%v home=%v sep=%v gary=%v)", rootBtn, homeBtn, sepLbl, garyBtn)
		}
		if rootBtn.Geometry().X <= 0 {
			t.Errorf("expected positive spacing before root button, got x=%d", rootBtn.Geometry().X)
		}
		rootRight := rootBtn.Geometry().X + rootBtn.Geometry().Width
		if gap := homeBtn.Geometry().X - rootRight; gap < 0 {
			t.Errorf("root button overlaps first segment: gap=%d", gap)
		}
		// Check visual spacing after root "/" and around separator "/" match within 1px.
		fm := homeBtn.FontMetrics()
		slashW := fm.HorizontalAdvance("/")
		homeTextW := fm.HorizontalAdvance("home")
		garyTextW := fm.HorizontalAdvance("gary")
		fm.Delete()

		rootCenter := scrollG.X + rootBtn.Geometry().X + rootBtn.Geometry().Width/2
		homeLeft := scrollG.X + homeBtn.Geometry().X + (homeBtn.Geometry().Width-homeTextW)/2
		homeRight := homeLeft + homeTextW
		sepCenter := scrollG.X + sepLbl.Geometry().X + sepLbl.Geometry().Width/2
		garyLeft := scrollG.X + garyBtn.Geometry().X + (garyBtn.Geometry().Width-garyTextW)/2

		leftOfRoot := rootCenter - slashW/2 - 1 // inside 1px left border
		rightOfRoot := homeLeft - (rootCenter + (slashW+1)/2)
		leftOfSep := (sepCenter - slashW/2) - homeRight
		rightOfSep := garyLeft - (sepCenter + (slashW+1)/2)
		absDiff := func(a, b int) int {
			if a > b {
				return a - b
			}
			return b - a
		}
		if leftOfRoot < rightOfRoot || absDiff(rightOfRoot, leftOfSep) > 1 || absDiff(leftOfSep, rightOfSep) > 1 {
			t.Errorf("unexpected pathbar slash spacing: leftOfRoot=%d rightOfRoot=%d leftOfSep=%d rightOfSep=%d",
				leftOfRoot, rightOfRoot, leftOfSep, rightOfSep)
		}
	})
}

func TestFocusOutExitsEditMode(t *testing.T) {
	qutetest.Run(t, func() {
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(420, 120)
		lay := qtwidgets.NewQVBoxLayout(win)

		pb := New(win, nil)
		pb.SetURL("file:///home/gary")
		other := qtwidgets.NewQLineEdit(win)
		lay.AddWidget(pb.Widget())
		lay.AddWidget(other)
		win.Show()
		win.ActivateWindow()
		qutetest.Wait(20)

		pb.SetEditing(true)
		qutetest.Wait(20)
		if !pb.IsEditing() || !pb.LineEdit().HasFocus() {
			t.Fatalf("expected editing=true and focus on path line edit (editing=%v focus=%v)", pb.IsEditing(), pb.LineEdit().HasFocus())
		}

		// Popup focus loss (e.g. QLineEdit right-click context menu) keeps edit mode active.
		popupEv := qtgui.NewQFocusEventWithTypeFull(qtcore.QEventFocusOut, qtcore.PopupFocusReason)
		qtcore.QCoreApplicationSendEvent(pb.LineEdit(), popupEv)
		popupEv.Delete()
		if !pb.IsEditing() {
			t.Errorf("PopupFocusReason should keep path bar in edit mode")
		}

		// Moving focus to another widget returns path bar to breadcrumb mode without stealing focus back.
		other.SetFocus()
		qutetest.Wait(20)
		if pb.IsEditing() {
			t.Errorf("moving focus away should exit edit mode")
		}
		if pb.EditButton().IsChecked() {
			t.Errorf("Edit button should be unchecked after focus loss")
		}
		if !pb.scroll.IsVisible() {
			t.Errorf("breadcrumb scroll area should be visible after focus loss")
		}
		if !other.HasFocus() {
			t.Errorf("focus should remain on the newly focused widget")
		}
	})
}

func TestPathBarNavigationCancelAndShortcutHint(t *testing.T) {
	qutetest.Run(t, func() {
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(480, 90)
		lay := qtwidgets.NewQVBoxLayout(win)

		pb := New(win, nil)
		lay.AddWidget(pb.Widget())
		win.Show()
		win.ActivateWindow()
		qutetest.Wait(20)

		pb.SetEditShortcutHint("Ctrl+G")
		if got := pb.EditButton().ToolTip(); got != "Edit path (Ctrl+G)" {
			t.Errorf("ToolTip = %q, want Edit path (Ctrl+G)", got)
		}
		pb.SetEditShortcutHint("")
		if got := pb.EditButton().ToolTip(); got != "Edit path" {
			t.Errorf("empty shortcut ToolTip = %q, want Edit path", got)
		}

		var navigated string
		cancelled := 0
		pb.OnNavigate(func(rawURL string) { navigated = rawURL })
		pb.OnCancel(func() { cancelled++ })
		pb.SetURL("file:///home/gary")
		qutetest.Wait(20)

		// Clicking a breadcrumb segment triggers OnNavigate with its target URL.
		for _, child := range pb.scroll.Widget().Children() {
			if btn := qtwidgets.QToolButtonCast(child); btn != nil && btn.Text() == "home" {
				qutetest.Click(btn)
				break
			}
		}
		if navigated != "file:///home" {
			t.Errorf("clicking 'home' navigated to %q, want file:///home", navigated)
		}

		// Pressing Return in edit mode exits edit mode and invokes OnNavigate.
		pb.SetEditing(true)
		pb.LineEdit().SetText("/var/tmp")
		qutetest.Key(pb.LineEdit(), qtcore.Key_Return, 0)
		if pb.IsEditing() || navigated != "/var/tmp" {
			t.Errorf("Return in edit mode: editing=%v navigated=%q", pb.IsEditing(), navigated)
		}

		// Pressing Escape exits edit mode and invokes OnCancel.
		pb.SetEditing(true)
		qutetest.Key(pb.LineEdit(), qtcore.Key_Escape, 0)
		if pb.IsEditing() || cancelled != 1 {
			t.Errorf("Escape in edit mode: editing=%v cancelled=%d", pb.IsEditing(), cancelled)
		}

		// SetURL while editing exits edit mode.
		pb.SetEditing(true)
		pb.SetURL("file:///tmp")
		if pb.IsEditing() {
			t.Errorf("SetURL should exit edit mode")
		}

		// RefreshPalette updates breadcrumb palette safely without entering edit mode.
		pb.RefreshPalette()
		if pb.IsEditing() {
			t.Errorf("RefreshPalette should not enter edit mode")
		}
	})
}

func TestPathBarEdgeCases(t *testing.T) {
	// Password in remote URL must NOT be exposed in breadcrumb labels.
	segs := Segments("sftp://alice:supersecret@example.com/home/work")
	if len(segs) != 3 || segs[0].Label != "sftp://alice@example.com/" {
		t.Errorf("remote password Segments = %+v, want root label sftp://alice@example.com/", segs)
	}

	// Remote file:// URL preserves host in both Segments and EditableText.
	remSegs := Segments("file://nas.local/share/docs")
	if len(remSegs) != 3 || remSegs[0].Label != "file://nas.local/" || remSegs[0].URL != "file://nas.local/" {
		t.Errorf("remote file:// Segments = %+v", remSegs)
	}
	if got := EditableText("file://nas.local/share/docs"); got != "file://nas.local/share/docs" {
		t.Errorf("EditableText(remote file://) = %q, want full URL", got)
	}

	qutetest.Run(t, func() {
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(240, 90)
		lay := qtwidgets.NewQVBoxLayout(win)

		pm := qtgui.NewQPixmapWithW(16, 16)
		pm.Fill()
		ic := qtgui.NewQIconWithPixmap(pm)
		pm.Delete()
		defer ic.Delete()

		pb := New(win, ic)
		lay.AddWidget(pb.Widget())
		win.Show()
		win.ActivateWindow()

		cancelled := 0
		pb.OnCancel(func() { cancelled++ })

		// 1. Directory names containing '&' must be escaped to '&&' for Qt buttons.
		pb.SetURL("file:///tmp/R&D/Rock & Roll")
		qutetest.Wait(20)
		foundRD, foundRock := false, false
		for _, child := range pb.scroll.Widget().Children() {
			if btn := qtwidgets.QToolButtonCast(child); btn != nil {
				switch btn.Text() {
				case "R&&D":
					foundRD = true
				case "Rock && Roll":
					foundRock = true
				}
			}
		}
		if !foundRD || !foundRock {
			t.Errorf("ampersand escaping failed (foundRD=%v foundRock=%v)", foundRD, foundRock)
		}

		// 2. Overflowing deep path scrolls to the right edge so the current dir is visible.
		pb.SetURL("file:///very-long-directory-one/very-long-directory-two/very-long-directory-three/current-leaf")
		qutetest.Wait(40)
		hbar := pb.scroll.HorizontalScrollBar()
		if hbar.Maximum() <= 0 {
			t.Errorf("expected overflowing breadcrumb scrollbar maximum > 0, got %d", hbar.Maximum())
		} else if hbar.Value() != hbar.Maximum() {
			t.Errorf("overflowing breadcrumb scroll value = %d, want %d (right edge)", hbar.Value(), hbar.Maximum())
		}

		// 3. ActiveWindowFocusReason (Alt+Tab) must preserve edit mode.
		pb.SetEditing(true)
		qutetest.Wait(20)
		winFocusOut := qtgui.NewQFocusEventWithTypeFull(qtcore.QEventFocusOut, qtcore.ActiveWindowFocusReason)
		qtcore.QCoreApplicationSendEvent(pb.LineEdit(), winFocusOut)
		winFocusOut.Delete()
		if !pb.IsEditing() {
			t.Errorf("ActiveWindowFocusReason unexpectedly exited edit mode")
		}

		// 4. Pressing Return on empty text and clicking Edit button off both invoke OnCancel.
		pb.LineEdit().SetText("   ")
		qutetest.Key(pb.LineEdit(), qtcore.Key_Return, 0)
		if pb.IsEditing() || cancelled != 1 {
			t.Errorf("empty Return: editing=%v cancelled=%d, want false & 1", pb.IsEditing(), cancelled)
		}
		qutetest.Click(pb.EditButton())
		if !pb.IsEditing() {
			t.Errorf("clicking EditButton did not enter edit mode")
		}
		qutetest.Click(pb.EditButton())
		if pb.IsEditing() || cancelled != 2 {
			t.Errorf("clicking EditButton off: editing=%v cancelled=%d, want false & 2", pb.IsEditing(), cancelled)
		}

		// 5. KeyPressEvent in breadcrumb mode must be ignored (not swallowed).
		keyEv := qtgui.NewQKeyEvent(qtcore.QEventKeyPress, int(qtcore.Key_A), qtcore.NoModifier)
		qtcore.QCoreApplicationSendEvent(pb.LineEdit(), keyEv)
		if keyEv.IsAccepted() {
			t.Errorf("key event in breadcrumb mode was swallowed instead of ignored")
		}
		keyEv.Delete()
	})
}

func TestPathBarActiveHighlightAndInteract(t *testing.T) {
	qutetest.Run(t, func() {
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(420, 90)
		lay := qtwidgets.NewQVBoxLayout(win)

		pb := New(win, nil)
		pb.SetURL("file:///home/gary")
		lay.AddWidget(pb.Widget())
		win.Show()
		win.ActivateWindow()
		qutetest.Wait(20)

		if pb.ActiveHighlight() {
			t.Errorf("ActiveHighlight should default to false")
		}
		pb.SetActiveHighlight(true)
		pb.SetActiveHighlight(true) // idempotent
		if !pb.ActiveHighlight() {
			t.Errorf("ActiveHighlight should be true after SetActiveHighlight(true)")
		}
		pb.RefreshPalette()
		// Exercise palette & style change event filter branches.
		palEv := qtcore.NewQEvent(qtcore.QEventApplicationPaletteChange)
		qtcore.QCoreApplicationSendEvent(pb.LineEdit(), palEv)
		palEv.Delete()
		styleEv := qtcore.NewQEvent(qtcore.QEventStyleChange)
		qtcore.QCoreApplicationSendEvent(pb.LineEdit(), styleEv)
		styleEv.Delete()
		qutetest.Wait(20)
		pb.SetActiveHighlight(false)
		if pb.ActiveHighlight() {
			t.Errorf("ActiveHighlight should be false after SetActiveHighlight(false)")
		}

		interacted := 0
		pb.OnInteract(func() { interacted++ })
		for _, child := range pb.scroll.Widget().Children() {
			if btn := qtwidgets.QToolButtonCast(child); btn != nil && btn.Text() == "home" {
				qutetest.Click(btn)
				break
			}
		}
		if interacted == 0 {
			t.Errorf("clicking breadcrumb did not trigger OnInteract")
		}
		before := interacted
		qutetest.Click(pb.EditButton())
		if interacted <= before {
			t.Errorf("clicking Edit button did not trigger OnInteract")
		}
		// Clicking empty area in breadcrumb scroll viewport triggers OnInteract.
		pb.SetEditing(false)
		before = interacted
		vp := pb.scroll.Viewport()
		qutetest.ClickAt(vp, qtcore.LeftButton, qtcore.QPoint{X: vp.Width() - 5, Y: vp.Height() / 2})
		if interacted <= before {
			t.Errorf("clicking empty viewport area did not trigger OnInteract")
		}

		// Segments on empty string returns nil.
		if segs := Segments(""); segs != nil {
			t.Errorf("Segments('') = %+v, want nil", segs)
		}

		// Methods called after widget destruction must safely no-op.
		pb2 := New(nil, nil)
		pb2.Widget().Delete()
		pb2.SetURL("file:///tmp")
		pb2.SetEditing(true)
		pb2.SetEditShortcutHint("Ctrl+L")
		pb2.RefreshPalette()
		pb2.rebuildCrumbs()
	})
}
