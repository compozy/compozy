//go:build !linux && !darwin

package agentimport

import (
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
)

// Request a single replacement. If the filesystem cannot replace a populated
// directory, keep the current definition in place and refuse the publication.
func exchange(stage, destination string) error {
	home, err := fileutil.OpenDirectoryForMutation(filepath.Dir(stage))
	if err != nil {
		return err
	}
	defer closeImportFile(home)
	agents, err := fileutil.OpenDirectoryForMutation(filepath.Dir(destination))
	if err != nil {
		return err
	}
	defer closeImportFile(agents)
	source, err := home.OpenDirectoryForMove(filepath.Base(stage))
	if err != nil {
		return err
	}
	defer closeImportFile(source)
	result, err := source.MoveTo(agents, filepath.Base(destination), true)
	if result.Committed() {
		return nil
	}
	return err
}
