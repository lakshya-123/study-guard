package win

// This file has no build tag so the menu's shape can be checked on any OS.

// MenuItem is one line of the tray menu. ID 0 (or Grayed) is a greyed line that does nothing.
type MenuItem struct {
	ID      int
	Text    string
	Default bool // drawn bold (MFS_DEFAULT): what a click on the tray icon does
	Grayed  bool
	Sep     bool
}
