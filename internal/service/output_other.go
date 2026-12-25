//go:build !darwin

package service

// CaptureOutput does nothing here: the journal of systemd keeps the output of the service.
func CaptureOutput(string) error { return nil }
