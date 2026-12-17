package app

import (
	"bytes"
	"fmt"
	"os"

	"github.com/nomad-software/scout/internal/appicon"
	"github.com/nomad-software/scout/internal/icons"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/qute/qtsvg"
)

// appIcon returns Scout's application icon from the embedded PNG.
func appIcon() *qtgui.QIcon {
	pixmap := qtgui.NewQPixmap()
	defer pixmap.Delete()
	pixmap.LoadFromData(appicon.PNG)
	// The icon keeps a copy of the picture.
	return qtgui.NewQIconWithPixmap(pixmap)
}

// toolbarIcon returns an SVG-backed QIcon drawn dynamically in the current Qt
// palette colours (active text, disabled text, or highlighted text).
func toolbarIcon(name string) *qtgui.QIcon {
	data, err := icons.SVG(name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "scout:", err)
		return qtgui.NewQIcon()
	}
	return qtgui.NewQIconWithIconEngine(newIconEngine(name, data))
}

type iconEngine struct {
	qtgui.QIconEngineBase
	name string
	data []byte
}

func newIconEngine(name string, data []byte) *iconEngine {
	e := &iconEngine{name: name, data: data}
	qtgui.NewQIconEngineWith(e)
	return e
}

func (e *iconEngine) Paint(p *qtgui.QPainter, rect qtcore.QRect, mode qtgui.QIconMode, _ qtgui.QIconState) {
	e.paint(p, qtcore.QRectF{
		X:      float64(rect.X),
		Y:      float64(rect.Y),
		Width:  float64(rect.Width),
		Height: float64(rect.Height),
	}, mode)
}

func (e *iconEngine) Pixmap(size qtcore.QSize, mode qtgui.QIconMode, _ qtgui.QIconState) *qtgui.QPixmap {
	img := qtgui.NewQImageWithSize(size, qtgui.QImageFormat_ARGB32_Premultiplied)
	defer img.Delete()
	img.FillColor(qtgui.QColor{})
	p := qtgui.NewQPainterOn(img)
	defer p.Delete()
	e.paint(p, qtcore.QRectF{Width: float64(size.Width), Height: float64(size.Height)}, mode)
	p.End()
	return qtgui.QPixmapFromImage(img)
}

func (e *iconEngine) Clone() *qtgui.QIconEngine {
	return newIconEngine(e.name, e.data).QIconEngine
}

func (e *iconEngine) paint(p *qtgui.QPainter, rect qtcore.QRectF, mode qtgui.QIconMode) {
	p.SetRenderHint(qtgui.QPainterAntialiasing)
	svgRenderer(e.name, e.data, iconColour(mode)).RenderWithRectF(p, rect)
}

func iconColour(mode qtgui.QIconMode) string {
	palette := qtgui.QGuiApplicationPalette()
	defer palette.Delete()
	switch mode {
	case qtgui.QIconDisabled:
		return palette.GroupColor(qtgui.QPaletteDisabled, qtgui.QPaletteWindowText).Name()
	case qtgui.QIconSelected:
		return palette.GroupColor(qtgui.QPaletteActive, qtgui.QPaletteHighlightedText).Name()
	}
	return palette.GroupColor(qtgui.QPaletteActive, qtgui.QPaletteWindowText).Name()
}

var svgRenderers = map[string]*qtsvg.QSvgRenderer{}

func svgRenderer(name string, data []byte, colour string) *qtsvg.QSvgRenderer {
	key := name + " " + colour
	r, ok := svgRenderers[key]
	if !ok {
		r = qtsvg.NewQSvgRendererWithBytes(bytes.ReplaceAll(data, []byte("currentColor"), []byte(colour)), nil)
		svgRenderers[key] = r
	}
	return r
}
