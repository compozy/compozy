//go:build !darwin

package store

import "os"

func fullSyncSQLiteUpgradeFile(file *os.File) error { return file.Sync() }
