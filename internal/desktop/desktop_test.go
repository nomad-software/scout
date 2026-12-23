package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEntry(t *testing.T) {
	entry := desktopEntry("/home/me/bin/scout", "scout", "/home/me/.local/share/icons/hicolor/256x256/apps/scout.png")
	for _, line := range []string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=Scout",
		"GenericName=File Manager",
		"Exec=/home/me/bin/scout %u",
		"TryExec=/home/me/bin/scout",
		"Icon=/home/me/.local/share/icons/hicolor/256x256/apps/scout.png",
		"Categories=System;FileTools;FileManager;",
		"MimeType=inode/directory;",
		"Terminal=false",
		"StartupWMClass=scout",
	} {
		if !strings.Contains(entry, line+"\n") {
			t.Errorf("no %q in\n%s", line, entry)
		}
	}
	if !strings.HasPrefix(entry, "[Desktop Entry]\n") {
		t.Errorf("entry does not start with its group:\n%s", entry)
	}
}

func TestExecQuoting(t *testing.T) {
	for path, want := range map[string]string{
		"/opt/scout":                      "/opt/scout %u",
		"/home/me/My Apps/Scout.AppImage": `"/home/me/My Apps/Scout.AppImage" %u`,
		`/tmp/a"b`:                        `"/tmp/a\\"b" %u`,
		"/tmp/$HOME/x":                    `"/tmp/\\$HOME/x" %u`,
		"/tmp/100%/x":                     "/tmp/100%%/x %u",
		`/tmp/back\slash`:                 `"/tmp/back\\\\slash" %u`,
	} {
		entry := desktopEntry(path, "x", "/x.png")
		if !strings.Contains(entry, "\nExec="+want+"\n") {
			t.Errorf("Exec for %q: want %q in\n%s", path, want, entry)
		}
	}
}

func TestExecutable(t *testing.T) {
	// An AppImage is started again through the AppImage itself.
	t.Setenv("APPIMAGE", "/home/me/Apps/Scout-x86_64.AppImage")
	if got, err := executable(); err != nil || got != "/home/me/Apps/Scout-x86_64.AppImage" {
		t.Errorf("in an AppImage: %q, %v", got, err)
	}

	// Otherwise it is the program itself, with any links followed.
	t.Setenv("APPIMAGE", "")
	got, err := executable()
	if err != nil || !filepath.IsAbs(got) {
		t.Fatalf("executable() = %q, %v", got, err)
	}
	if resolved, _ := filepath.EvalSymlinks(got); resolved != got {
		t.Errorf("links not followed: %q is %q", got, resolved)
	}
}

func TestDir(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/data/home")
	if got, err := dataDir(); err != nil || got != "/data/home" {
		t.Errorf("with XDG_DATA_HOME: %q, %v", got, err)
	}
	// A relative one is ignored, as the specification says.
	t.Setenv("XDG_DATA_HOME", "relative")
	t.Setenv("HOME", "/home/me")
	if got, err := dataDir(); err != nil || got != "/home/me/.local/share" {
		t.Errorf("without XDG_DATA_HOME: %q, %v", got, err)
	}
}

func TestWrite(t *testing.T) {
	data := t.TempDir()
	entryPath := filepath.Join(data, "applications", "scout.desktop")
	iconPath := filepath.Join(data, "icons", "hicolor", "256x256", "apps", "scout.png")

	if err := write(data, "/opt/one/scout", "scout", []byte("png")); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(entryPath)
	if err != nil || !strings.Contains(string(entry), "Exec=/opt/one/scout %u\n") {
		t.Fatalf("entry %q, %v", entry, err)
	}
	if icon, err := os.ReadFile(iconPath); err != nil || string(icon) != "png" {
		t.Errorf("icon %q, %v", icon, err)
	}
	if info, err := os.Stat(entryPath); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("entry mode %v, %v", info.Mode(), err)
	}

	// The same again leaves the files alone.
	old := time.Now().Add(-time.Hour)
	os.Chtimes(entryPath, old, old)
	if err := write(data, "/opt/one/scout", "scout", []byte("png")); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(entryPath); !info.ModTime().Equal(old) {
		t.Error("an entry that was already right was written again")
	}

	// Run from elsewhere, or under another name, it is rewritten.
	if err := write(data, "/home/me/Apps/Scout.AppImage", "scout", []byte("png")); err != nil {
		t.Fatal(err)
	}
	entry, _ = os.ReadFile(entryPath)
	if !strings.Contains(string(entry), "Exec=/home/me/Apps/Scout.AppImage %u\n") || strings.Contains(string(entry), "/opt/one") {
		t.Errorf("entry not rewritten:\n%s", entry)
	}
	// No temporary files are left behind.
	if files, _ := os.ReadDir(filepath.Dir(entryPath)); len(files) != 1 {
		t.Errorf("files left in applications: %v", files)
	}
}

func TestInstall(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("APPIMAGE", "/home/me/Apps/My Scout.AppImage")

	icon := []byte("\x89PNG icon")
	if err := Install(icon); err != nil {
		t.Fatal(err)
	}

	// The entry starts the AppImage, quoted as its name has a space.
	entry, err := os.ReadFile(filepath.Join(data, "applications", "scout.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	self, _ := os.Executable()
	// The icon is named by its path, not looked for in the theme.
	image := filepath.Join(data, "icons", "hicolor", "256x256", "apps", "scout.png")
	for _, line := range []string{`Exec="/home/me/Apps/My Scout.AppImage" %u`, "Icon=" + image, "StartupWMClass=" + filepath.Base(self)} {
		if !strings.Contains(string(entry), line+"\n") {
			t.Errorf("no %q in\n%s", line, entry)
		}
	}

	// The icon is the one given.
	if got, err := os.ReadFile(image); err != nil || string(got) != string(icon) {
		t.Errorf("icon %q, %v", got, err)
	}
}

func TestInstallSkipsTemporaryExecutable(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("APPIMAGE", filepath.Join(os.TempDir(), "go-build123", "scout"))

	if err := Install([]byte("png")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "applications", "scout.desktop")); !os.IsNotExist(err) {
		t.Errorf("expected no desktop entry for temporary executable, err=%v", err)
	}
}

func TestWriteFileEmpty(t *testing.T) {
	// Nothing to write writes nothing, leaving what is there.
	path := filepath.Join(t.TempDir(), "file")
	if err := writeFile(path, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("a file was written of nothing: %v", err)
	}
}

func TestWriteFileErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// A folder cannot be made under a file.
	if err := writeFile(filepath.Join(file, "below", "x"), []byte("x")); err == nil {
		t.Error("writeFile under a file succeeded")
	}
	// A folder in the way cannot be replaced, and nothing is left behind.
	folder := filepath.Join(dir, "folder")
	if err := os.MkdirAll(filepath.Join(folder, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(folder, []byte("x")); err == nil {
		t.Error("writeFile over a folder succeeded")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("files left behind: %v", entries)
	}
}

func TestWriteFileUnwritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write into any folder")
	}
	// A folder that cannot be written to has no room for the temporary file.
	dir := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if err := writeFile(filepath.Join(dir, "x"), []byte("x")); err == nil {
		t.Error("writeFile into a folder that cannot be written to succeeded")
	}
}

func TestWriteErrors(t *testing.T) {
	// Data under a file has neither folder, and both are said to fail.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := write(file, "/opt/scout", "scout", []byte("png"))
	if err == nil {
		t.Fatal("write under a file succeeded")
	}
	if n := strings.Count(err.Error(), "\n") + 1; n != 2 {
		t.Errorf("write said %d errors, want 2: %v", n, err)
	}
}

func TestInstallWithoutHome(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("APPIMAGE", "/opt/scout")
	if err := Install([]byte("png")); err == nil {
		t.Error("Install with nowhere to install succeeded")
	}
}

// TestPackagedEntry checks that the packaged desktop entry matches the one
// written at start, except for where the program and its icon live.
func TestPackagedEntry(t *testing.T) {
	packaged, err := os.ReadFile(filepath.Join("..", "..", "packaging", "scout.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	keys := func(entry string) map[string]string {
		m := map[string]string{}
		for line := range strings.Lines(entry) {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				m[k] = v
			}
		}
		return m
	}
	got, want := keys(string(packaged)), keys(desktopEntry(Name, Name, Name))
	delete(want, "TryExec")
	for k, v := range want {
		if got[k] != v {
			t.Errorf("packaging/scout.desktop has %s=%q, want %q", k, got[k], v)
		}
	}
	if !strings.HasPrefix(string(packaged), "[Desktop Entry]\n") {
		t.Error("packaging/scout.desktop does not start with its group")
	}
}

func TestWriteEmptyIconAndTemporarySymlink(t *testing.T) {
	data := t.TempDir()
	if err := write(data, "/opt/scout", "scout", nil); err != nil {
		t.Fatal(err)
	}
	entry, err := os.ReadFile(filepath.Join(data, "applications", "scout.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(entry), "Icon=scout\n") {
		t.Errorf("empty icon should fall back to Icon=scout, got:\n%s", entry)
	}

	// Symlinked TMPDIR must still be detected by temporary().
	realTmp := t.TempDir()
	linkTmp := filepath.Join(t.TempDir(), "tmp-link")
	if err := os.Symlink(realTmp, linkTmp); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", linkTmp)
	binInReal := filepath.Join(realTmp, "go-build", "scout")
	if !temporary(binInReal) {
		t.Errorf("temporary(%q) with symlinked TMPDIR=%q = false, want true", binInReal, linkTmp)
	}
	sibling := linkTmp + "2/scout"
	if temporary(sibling) {
		t.Errorf("temporary(%q) = true, want false for sibling prefix", sibling)
	}

	// Escape special desktop entry characters.
	if got := escape("a\nb\tc\rd\\e"); got != `a\nb\tc\rd\\e` {
		t.Errorf("escape() = %q", got)
	}
}
