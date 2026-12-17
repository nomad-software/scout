package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/nomad-software/gokio"
	"github.com/nomad-software/qute"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtgui"
	"github.com/nomad-software/scout/internal/app"
	"github.com/nomad-software/scout/internal/appicon"
	"github.com/nomad-software/scout/internal/desktop"
)

func main() {
	shot := flag.String("screenshot", "", "render the window to this PNG and exit")
	dumpTree := flag.Bool("tree", false, "with -screenshot, also print the Qt object tree")
	configPath := flag.String("config", "", "override settings JSON path (defaults to ~/.config/scout/settings.json)")
	flag.Parse()

	if *shot != "" && os.Getenv("QT_QPA_PLATFORM") == "" {
		_ = os.Setenv("QT_QPA_PLATFORM", "offscreen")
	}

	var startPath string
	if flag.NArg() > 0 {
		startPath = flag.Arg(0)
	}

	os.Exit(qute.Main(func() {
		qtcore.QCoreApplicationSetApplicationName(desktop.Name)
		// Under Wayland this is the name a window goes by, which a desktop
		// matches to the desktop entry of that name for its icon and its
		// place in the task bar.
		qtgui.QGuiApplicationSetDesktopFileName(desktop.Name)

		// Write or update the user's desktop entry and icon so Scout appears
		// in desktop menus, docks, and folder-openers pointing at this binary.
		if *shot == "" && os.Getenv("SCOUT_NO_DESKTOP_ENTRY") == "" {
			if err := desktop.Install(appicon.PNG); err != nil {
				fmt.Fprintln(os.Stderr, "scout: the desktop entry could not be written:", err)
			}
		}

		gokio.Attach()

		w := app.NewWindow(app.Options{
			StartURL:   startPath,
			ConfigPath: *configPath,
		})
		w.Show()

		if *shot != "" {
			qute.Post(func() {
				if err := qute.SaveScreenshot(w.QMainWindow(), *shot); err != nil {
					log.Fatal(err)
				}
				if *dumpTree {
					fmt.Println(qute.DumpTree(w.QMainWindow()))
				}
				qute.Quit(0)
			})
		}
	}))
}
