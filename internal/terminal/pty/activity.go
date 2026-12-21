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
