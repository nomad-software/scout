# fml — File Manager for Linux (KDE / Qt 6 / KIO)

A clean, Nautilus-inspired, keyboard-first file manager for KDE built with Go,
[qute](https://github.com/nomad-software/qute) (Qt 6 Widgets), and
[gokio](https://github.com/nomad-software/gokio) (KF6 KIO).

## Design Decisions
- **View**: Expandable tree list view (`QTreeView` backed by `KDirModel` + `KDirSortFilterProxyModel`).
- **Sidebar**: KDE **Places** (`KFilePlacesView` + `KFilePlacesModel`), excluding recent items (`recentlyused`, `recentdocuments`, `timeline`).
- **Settings**: JSON config in `$XDG_CONFIG_HOME/fml/settings.json` (defaults to `~/.config/fml/settings.json`), remembering window size from the start.
- **No recent items**: Recent items are intentionally unsupported.

---

## Milestones

### Milestone 0 — Skeleton & Test Harness
- [x] Initialize `go.mod` referencing local `qute` and `gokio`
- [x] Create `internal/config` for `~/.config/fml/settings.json` (window size, sidebar width, view prefs)
- [x] Bare `QMainWindow` wiring `qute.Main` + `gokio.Attach`
- [x] Headless `qutetest` smoke test + screenshot test

### Milestone 1 — Read-Only Expandable Tree Browser
- [x] Places sidebar (`KFilePlacesView` + `KFilePlacesModel`) with recent schemes excluded
- [x] Notepad-style toolbar: Back, Forward, Up | New (split popup menu) | Search | Settings | Quit
- [x] Full-width custom path bar with plain `/` separators (no menus) and an always-visible Edit button on the right (`Ctrl+L`)
- [x] Settings dialog (`Ctrl+,`) persisting all settings to `~/.config/fml/settings.json`
- [x] Expandable `QTreeView` backed by `KDirModel` → `KDirSortFilterProxyModel` (Name, Size, Modified columns; folders-first natural sort)
- [x] Sync navigation across Places, `KUrlNavigator`, history buttons, Enter/double-click on folders, and `Right`/`Left` expand/collapse
- [x] Open files with KDE default applications (`kiogui.OpenUrlJob`)
- [x] Status bar: item count, selection count/size, and free space (`kiocore.FileSystemFreeSpace`)
- [x] Persist window size, splitter width, sort column/order, and column widths in `~/.config/fml/settings.json`

### Milestone 2 — Core File Operations & Context Menu
- [ ] Copy / Cut / Paste (`QClipboard` + KIO `PasteJob` / `SetClipboardDataCut`)
- [ ] Move to Trash (`Del`) and Permanent Delete (`Shift+Del`) via `DeleteOrTrashJob`
- [ ] Inline Rename (`F2`) and New Folder (`Ctrl+Shift+N`) targeting the selected/expanded directory
- [ ] Undo (`Ctrl+Z`) via `kiowidgets.FileUndoManager`
- [ ] Right-click context menu: Open, Open With (`KOpenWithDialog`), `KFileItemActions`, Properties (`KPropertiesDialog`), Open in Terminal (`KTerminalLauncherJob`)

### Milestone 3 — Daily-Driver Ergonomics
- [ ] Tabs (`Ctrl+T`, `Ctrl+W`, middle-click folder to open in new tab)
- [ ] Inline filter bar (`Ctrl+F`) with recursive filtering across expanded folders
- [ ] Hidden files toggle (`Ctrl+H`) persisted in `settings.json`
- [ ] Drag & Drop (`kiowidgets.DropJob`) onto folders and Places
- [ ] Keyboard shortcut polish (`Alt+Left`, `Alt+Right`, `Alt+Up`, `Ctrl+L`, `F5` refresh)

### Post-MVP (Deferred)
- [ ] Split view
- [ ] Custom `QStyledItemDelegate` visual polish
- [ ] Recursive search (ripgrep / Baloo)
- [ ] Batch rename
- [ ] Archive browsing / extraction UX
- [ ] Settings dialog UI
