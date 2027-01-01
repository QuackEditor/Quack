// Package termbridge describes the private pipe protocol. Neither the PTY
// implementation nor the terminal emulator is linked into the editor.
package termbridge

const Version = 3
const Palette = 1 << 25
const Overscan = 6
const MaxText = 4 << 20

type Request struct {
	WindowsSSH              bool
	Task                    []string
	Background              bool // Open without sending screen rows.
	EndX, EndY              int
	ID, Serial              int
	Op, Text, Dir, Fallback string
	SSH                     []string
	Cols, Rows, Offset      int
	X, Y, Button            int
	Ctrl, Shift, Alt        bool
}
type Frame struct {
	TaskIssue                          *TaskLocation
	TaskDone                           bool
	MetadataOnly                       bool // Only Title, Directory and ShellPID are populated.
	ShellPID                           int
	Reconnect                          string
	ID, Serial                         int
	Error, Clipboard, Directory, Title string
	Cols, Rows, History, Offset        int
	X, Y, Shape                        int
	Hidden, Blink, Mouse, Alt          bool
	Lines                              []Line
}
type Line struct {
	Y    int
	Runs []Run
}

// Adjacent single-width ASCII characters with identical attributes share
// one run. Wider graphemes keep their own cell boundaries.
type Run struct {
	X, Width   int
	Text, Link string
	FG, BG     uint32 // RGB plus one, zero means theme default
	Attr       byte
	Underline  bool
}

const (
	Bold = 1 << iota
	Faint
	Italic
	Blink
	RapidBlink
	Reverse
	Conceal
	Strike
)
