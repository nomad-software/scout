package pathbar

import (
	"os"
	"testing"

	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qutetest"
	"github.com/nomad-software/qute/qtwidgets"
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
		for _, child := range pb.scroll.Widget().Children() {
			if btn := qtwidgets.QToolButtonCast(child); btn != nil {
				if btn.Height() > vpH {
					t.Errorf("segment %q height=%d > viewport height=%d (will clip hover border)",
						btn.Text(), btn.Height(), vpH)
				}
				if btn.Text() == "gary" {
					btn.SetDown(true)
				}
			}
		}

		if shot := os.Getenv("FML_HOVER_SHOT"); shot != "" {
			qutetest.Wait(20)
			_ = qute.SaveScreenshot(win, shot)
		}
	})
}
