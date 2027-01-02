//go:build !windows

package admission

func windowsBattery() *bool { return nil }
