package pty

// HangupAdmission verifies the observed session and sends the signal under
// the same lock. The caller waits for exit only after admission returns.
type HangupAdmission func(send func() error) (bool, error)

// ProcessActivity describes the process tree at one instant. A failed read cannot prove inactivity.
type ProcessActivity struct {
	Verified       bool
	Foreground     bool
	Subprocess     bool
	ForegroundName string
}

// TerminalState is one cheap read of the controlling terminal. It never scans the process table,
// so it cannot prove that a shell is idle. ProcessActivity owns that proof.
type TerminalState struct {
	// Foreground reports that a program other than the launched process holds the terminal.
	Foreground bool
	// ForegroundGroup is the process group of that program. Zero means that the platform
	// cannot identify the program.
	ForegroundGroup int
	// LineModeKnown is false when the platform cannot read the line mode with a cheap call.
	// Canonical and Echo have no meaning then.
	LineModeKnown bool
	Canonical     bool
	Echo          bool
}
