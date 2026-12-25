package store

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

const sqliteUpgradeDiskPreflightStep = "disk_preflight"

// FreeDiskBytes reports the space that this process can use on the filesystem of path.
func FreeDiskBytes(path string) (uint64, error) { return sqliteUpgradeFreeBytes(path) }

// CheckDiskSpace includes WAL and the extra backup copy when hard links are unavailable.
func (s *SQLiteUpgradeSource) CheckDiskSpace(copyPath, backupPath string) error {
	return s.checkDiskSpace(copyPath, backupPath, sqliteUpgradeFreeBytes, os.Link)
}

// CheckSQLiteUpgradeDiskSpace checks combined space across one or more live SQLite files (e.g.
// core + telemetry in Subcase 1B), including their WAL files and non-link backup fallback space.
func CheckSQLiteUpgradeDiskSpace(sourcePaths []string, copyDirectory, backupDirectory string) error {
	return checkSQLiteUpgradeDiskSpace(sourcePaths, copyDirectory, backupDirectory, sqliteUpgradeFreeBytes, os.Link)
}

func (s *SQLiteUpgradeSource) checkDiskSpace(
	copyPath, backupPath string,
	freeBytes func(string) (uint64, error),
	link func(string, string) error,
) error {
	return checkSQLiteUpgradeDiskSpace(
		[]string{s.path},
		filepath.Dir(copyPath),
		filepath.Dir(backupPath),
		freeBytes,
		link,
	)
}

func checkSQLiteUpgradeDiskSpace(
	sourcePaths []string,
	copyDirectory, backupDirectory string,
	freeBytes func(string) (uint64, error),
	link func(string, string) error,
) error {
	if len(sourcePaths) == 0 {
		return sqliteUpgradeError(copyDirectory, sqliteUpgradeDiskPreflightStep, errors.New("no upgrade sources"))
	}
	for _, path := range []string{copyDirectory, backupDirectory} {
		if err := prepareSQLiteUpgradeDirectory(path); err != nil {
			return sqliteUpgradeError(path, sqliteUpgradeDiskPreflightStep, err)
		}
	}
	var totalDB, totalWAL int64
	for _, src := range sourcePaths {
		dbBytes, err := sqliteUpgradeFileSize(src, false)
		if err != nil {
			return sqliteUpgradeError(src, sqliteUpgradeDiskPreflightStep, err)
		}
		walBytes, err := sqliteUpgradeFileSize(src+"-wal", true)
		if err != nil {
			return sqliteUpgradeError(src+"-wal", sqliteUpgradeDiskPreflightStep, err)
		}
		if dbBytes > math.MaxInt64-totalDB || walBytes > math.MaxInt64-totalWAL {
			return sqliteUpgradeError(
				src,
				sqliteUpgradeDiskPreflightStep,
				errors.New("upgrade disk requirement exceeds supported byte size"),
			)
		}
		totalDB += dbBytes
		totalWAL += walBytes
	}
	linked, err := probeSQLiteUpgradeLink(copyDirectory, backupDirectory, link)
	if err != nil {
		return sqliteUpgradeError(backupDirectory, sqliteUpgradeDiskPreflightStep, err)
	}
	required, err := sqliteUpgradeRequiredBytes(totalDB, totalWAL, linked)
	if err != nil {
		return sqliteUpgradeError(sourcePaths[0], sqliteUpgradeDiskPreflightStep, err)
	}
	if err := checkSQLiteUpgradeDirFreeBytes(copyDirectory, required, freeBytes); err != nil {
		return err
	}
	if filepath.Clean(backupDirectory) != filepath.Clean(copyDirectory) {
		backupRequired := required
		if !linked {
			backupRequired = totalDB
		}
		if err := checkSQLiteUpgradeDirFreeBytes(backupDirectory, backupRequired, freeBytes); err != nil {
			return err
		}
	}
	return nil
}

func checkSQLiteUpgradeDirFreeBytes(
	directory string,
	required int64,
	freeBytes func(string) (uint64, error),
) error {
	available, err := freeBytes(directory)
	if err == nil && available <= math.MaxInt64 && int64(available) < required {
		return &SQLiteUpgradeError{
			Code: SQLiteUpgradeDiskSpace, Path: directory, Step: sqliteUpgradeDiskPreflightStep,
			RequiredBytes: required,
			Cause:         fmt.Errorf("upgrade requires %d free bytes; %d available", required, available),
		}
	}
	if err != nil {
		failure := sqliteUpgradeError(directory, sqliteUpgradeDiskPreflightStep, err)
		failure.RequiredBytes = required
		return failure
	}
	return nil
}

func sqliteUpgradeFileSize(path string, optional bool) (int64, error) {
	info, err := os.Lstat(path)
	if optional && errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() < 0 {
		return 0, fmt.Errorf("upgrade file must be regular: %s", path)
	}
	return info.Size(), nil
}

func sqliteUpgradeRequiredBytes(databaseBytes, walBytes int64, linked bool) (int64, error) {
	if databaseBytes > math.MaxInt64/2 || walBytes > math.MaxInt64/2-databaseBytes {
		return 0, errors.New("upgrade disk requirement exceeds supported byte size")
	}
	required := 2 * (databaseBytes + walBytes)
	if !linked {
		if required > math.MaxInt64-databaseBytes {
			return 0, errors.New("upgrade disk requirement exceeds supported byte size")
		}
		required += databaseBytes
	}
	return required, nil
}

func prepareSQLiteUpgradeDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return fileutil.SetPrivatePermissions(path, 0o700)
}

func probeSQLiteUpgradeLink(
	copyDirectory, backupDirectory string,
	link func(string, string) error,
) (linked bool, retErr error) {
	probe, err := os.CreateTemp(copyDirectory, ".upgrade-link-*")
	if err != nil {
		return false, err
	}
	defer func() { retErr = errors.Join(retErr, os.Remove(probe.Name())) }()
	if err := errors.Join(fileutil.CheckPrivateFile(probe), probe.Close()); err != nil {
		return false, err
	}
	backup := filepath.Join(backupDirectory, filepath.Base(probe.Name()))
	if err := link(probe.Name(), backup); err != nil {
		if sqliteUpgradeLinkUnavailable(err) {
			return false, nil
		}
		return false, err
	}
	return true, os.Remove(backup)
}
