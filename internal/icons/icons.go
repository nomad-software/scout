// Package icons holds the toolbar's icons, drawn as SVG in one style and
// embedded into the binary: outlines on a 24x24 grid, 1.5 stroke width with
// round ends and corners, in currentColor, which the UI tints from the active
// Qt palette. It has no dependency on Qt.
package icons

import (
	"embed"
	"fmt"
)

// Icon names.
const (
	Back     = "back"
	Forward  = "forward"
	Up       = "up"
	New      = "new"
	Split    = "split"
	Views    = "views"
	Search   = "search"
	Settings = "settings"
	Quit     = "quit"
	Edit     = "edit"
)

// Names lists every embedded icon.
var Names = []string{Back, Forward, Up, New, Split, Views, Search, Settings, Quit, Edit}

//go:embed svg/*.svg
var files embed.FS

// SVG returns the raw SVG bytes for name.
func SVG(name string) ([]byte, error) {
	data, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		return nil, fmt.Errorf("there is no icon %q", name)
	}
	return data, nil
}
