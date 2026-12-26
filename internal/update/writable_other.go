//go:build !linux && !darwin

package update

func canReplaceBinary(string) bool { return false }
