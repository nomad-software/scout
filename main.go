package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/nomad-software/scout/internal/app"
	"github.com/nomad-software/gokio"
	"github.com/nomad-software/qute"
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
