package pty

// ProcessActivity describes the process tree at one instant. A failed read cannot prove inactivity.
type ProcessActivity struct {
	Verified       bool
	Foreground     bool
	Subprocess     bool
	ForegroundName string
}
