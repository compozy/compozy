//go:build mage

package main

import (
	"fmt"
	"path/filepath"
	"strings"

	compozyupdate "github.com/compozy/compozy/internal/update"
)

// UpdateArchiveCheck validates one GoReleaser archive against the runtime self-update contract.
func UpdateArchiveCheck(archivePath string) error {
	lowerPath := strings.ToLower(strings.TrimSpace(archivePath))
	if strings.HasSuffix(lowerPath, ".zip") {
		return nil
	}
	if !strings.HasSuffix(lowerPath, ".tar.gz") {
		return fmt.Errorf("update archive check: unsupported archive format %q", archivePath)
	}

	binary := "compozy"
	if strings.Contains(filepath.Base(lowerPath), "_windows_") {
		binary = "compozy.exe"
	}
	policy := compozyupdate.PublicationArtifactPolicy()
	archiveSize, binarySize, err := compozyupdate.ValidateReleaseArchive(archivePath, binary, policy)
	if err != nil {
		return fmt.Errorf("update archive check %q: %w", archivePath, err)
	}
	reportReleaseSize(archivePath, "archive", archiveSize, policy.MaxArchiveBytes)
	reportReleaseSize(archivePath, binary, binarySize, policy.MaxBinaryBytes)
	return nil
}

func reportReleaseSize(archive, kind string, size, limit int64) {
	message := fmt.Sprintf("%s %s uses %d of %d bytes", filepath.Base(archive), kind, size, limit)
	if size*100 > limit*85 {
		fmt.Println("::warning::" + message + ". Less than 15% of the publication budget remains.")
		return
	}
	fmt.Println(message)
}
