package ops

import (
	"unsafe"

	"github.com/nomad-software/gokio/kiowidgets"
)

// InitUndo binds KIO::FileUndoManager's UI interface to parentWindow so any
// confirmation or error dialogs triggered during Undo parent cleanly.
func InitUndo(parentWindow unsafe.Pointer) {
	if ui := kiowidgets.FileUndoManagerSelf().UiInterface(); ui != nil && ui.Alive() {
		ui.SetParentWidget(parentWindow)
	}
}

// CanUndo reports whether KIO::FileUndoManager has a recorded file operation to undo.
func CanUndo() bool {
	return kiowidgets.FileUndoManagerSelf().IsUndoAvailable()
}

// UndoText returns the localized label for the next undoable operation (e.g. "Undo: Rename").
func UndoText() string {
	return kiowidgets.FileUndoManagerSelf().UndoText()
}

// Undo executes the most recent recorded KIO file operation undo.
func Undo() bool {
	mgr := kiowidgets.FileUndoManagerSelf()
	if !mgr.IsUndoAvailable() {
		return false
	}
	mgr.Undo()
	return true
}

// OnUndoFinished registers fn to run whenever a KIO undo job finishes and
// returns a function that disconnects the signal.
func OnUndoFinished(fn func()) func() {
	conn := kiowidgets.FileUndoManagerSelf().OnUndoJobFinished(fn)
	return func() {
		conn.Disconnect()
	}
}
