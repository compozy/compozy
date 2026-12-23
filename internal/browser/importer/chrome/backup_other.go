//go:build !darwin

package chrome

func excludeFromBackup(string) error { return nil }
