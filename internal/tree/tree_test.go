package tree

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nomad-software/scout/internal/bridge"
	"github.com/nomad-software/scout/internal/config"
	"github.com/nomad-software/gokio"
	"github.com/nomad-software/gokio/kiowidgets"
	"github.com/nomad-software/qute/qtcore"
	"github.com/nomad-software/qute/qtwidgets"
	"github.com/nomad-software/qute/qutetest"
)

var attachOnce sync.Once

func attachKIO() {
	attachOnce.Do(func() {
		qtcore.QCoreApplicationSetQuitLockEnabled(false)
		gokio.Attach()
	})
}

func TestMain(m *testing.M) {
	qutetest.TestMain(m)
}

func TestRenameSelectionLen(t *testing.T) {
	tests := []struct {
		name  string
		isDir bool
		want  int
	}{
		{"readme.md", false, 6},
		{"archive.tar.gz", false, 11},
		{".bashrc", false, 7},
		{"Makefile", false, 8},
		{"my.folder", true, 9},
		// UTF-8 multibyte characters must be counted in UTF-16 code units for Qt QLineEdit.
		{"café.txt", false, 4},
		{"日本語.txt", false, 3},
		// Non-BMP emoji is 2 UTF-16 code units (surrogate pair).
		{"🚀.png", false, 2},
	}
	for _, tc := range tests {
		if got := renameSelectionLen(tc.name, tc.isDir); got != tc.want {
			t.Errorf("renameSelectionLen(%q, dir=%v) = %d, want %d", tc.name, tc.isDir, got, tc.want)
		}
	}
}

func TestAlignmentAndColumnHelpers(t *testing.T) {
	def := cloneAlignments(nil)
	if def["size"] != config.AlignRight || def["modified"] != config.AlignLeft || def["permissions"] != config.AlignLeft {
		t.Errorf("default cloneAlignments = %+v", def)
	}
	custom := cloneAlignments(map[string]string{"size": config.AlignLeft, "modified": "invalid", "permissions": config.AlignRight})
	if custom["size"] != config.AlignLeft || custom["modified"] != config.AlignLeft || custom["permissions"] != config.AlignRight {
		t.Errorf("custom cloneAlignments = %+v", custom)
	}
	if !alignmentsEqual(def, nil) {
		t.Errorf("expected def equal to nil defaults")
	}
	if alignmentsEqual(def, custom) {
		t.Errorf("expected def != custom")
	}
	if isPaddedColumn(int(kiowidgets.KDirModelName)) {
		t.Errorf("Name column should not be padded")
	}
	for _, col := range []kiowidgets.KDirModelModelColumns{kiowidgets.KDirModelSize, kiowidgets.KDirModelModifiedTime, kiowidgets.KDirModelPermissions} {
		if !isPaddedColumn(int(col)) {
			t.Errorf("column %d should be padded", col)
		}
	}
}

func TestIsSelfOrDescendantDrop(t *testing.T) {
	qutetest.Run(t, func() {
		makeMime := func(raw string) *qtcore.QMimeData {
			md := qtcore.NewQMimeData()
			u := qtcore.NewQUrlWithUrl(raw)
			md.SetUrls([]*qtcore.QUrl{u})
			u.Delete()
			return md
		}

		md := makeMime("file:///tmp/alpha")
		defer md.Delete()

		if !isSelfOrDescendantDrop(md, "file:///tmp/alpha") {
			t.Errorf("expected self-drop to be rejected")
		}
		if !isSelfOrDescendantDrop(md, "file:///tmp/alpha/nested/deep") {
			t.Errorf("expected descendant drop to be rejected")
		}
		if isSelfOrDescendantDrop(md, "file:///tmp/alphabet") {
			t.Errorf("sibling with shared prefix must NOT be treated as descendant")
		}
		if isSelfOrDescendantDrop(md, "file:///tmp/beta") {
			t.Errorf("unrelated folder must NOT be rejected")
		}
	})
}

func TestFileTreeOpenFilterAndSelection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".secret"), []byte("hidden"), 0o644); err != nil {
		t.Fatal(err)
	}
	rootURL := bridge.NormalizeLocationURL(root)

	qutetest.Run(t, func() {
		attachKIO()
		win := qtwidgets.NewQWidget(nil)
		defer win.Delete()
		win.Resize(700, 400)
		lay := qtwidgets.NewQVBoxLayout(win)
		ft := New(win, config.Default().View)
		lay.AddWidget(ft.Widget())
		win.Show()

		ft.OpenURL(rootURL)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 2 {
			qutetest.Wait(20)
		}
		if ft.RowCount() != 2 {
			t.Fatalf("RowCount = %d, want 2", ft.RowCount())
		}
		if ft.TargetDirURL() != rootURL {
			t.Errorf("TargetDirURL with no selection = %q, want %q", ft.TargetDirURL(), rootURL)
		}

		// FocusFirstItem selects the first row ("sub/" since folders come first).
		ft.FocusFirstItem()
		qutetest.Wait(20)
		wantSubURL := bridge.NormalizeLocationURL(filepath.Join(root, "sub"))
		if got := ft.TargetDirURL(); got != wantSubURL {
			t.Errorf("TargetDirURL with folder selected = %q, want %q", got, wantSubURL)
		}

		// SetFilter narrows rows; clearing restores them.
		ft.SetFilter("a.txt")
		qutetest.Wait(20)
		if ft.RowCount() != 1 {
			t.Errorf("filtered RowCount = %d, want 1", ft.RowCount())
		}
		ft.SetFilter("")
		qutetest.Wait(20)
		if ft.RowCount() != 2 {
			t.Errorf("unfiltered RowCount = %d, want 2", ft.RowCount())
		}

		// SetShowHidden(true) reveals .secret.
		ft.SetShowHidden(true)
		deadline = time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && ft.RowCount() != 3 {
			qutetest.Wait(20)
		}
		if !ft.ShowHidden() || ft.RowCount() != 3 {
			t.Errorf("after SetShowHidden(true): show=%v rows=%d, want true & 3", ft.ShowHidden(), ft.RowCount())
		}
	})
}
