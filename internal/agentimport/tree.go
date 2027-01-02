package agentimport

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"

	"github.com/compozy/compozy/internal/fileutil"
)

var errDisplacedTree = errors.New("the displaced agent directory requires recovery")

func (s *Service) replaceAgent(home *fileutil.Directory, temp, name, copied string) error {
	completed, err := treeDigestAt(home, temp)
	if err != nil {
		return ErrConflict
	}
	stage := filepath.Join(filepath.Dir(s.agents), temp)
	destination := filepath.Join(s.agents, name)
	if err := s.exchange(stage, destination); err != nil {
		return err
	}
	// Inspect the directory that actually moved, even if the destination changed identity.
	if digest, err := treeDigestAt(home, temp); err == nil && digest == copied {
		return nil
	}
	if err := s.exchange(stage, destination); err != nil {
		return errors.Join(ErrConflict, errDisplacedTree, err)
	}
	// An editor could have saved another change while the new agent was live.
	if digest, err := treeDigestAt(home, temp); err != nil || digest != completed {
		return errors.Join(ErrConflict, errDisplacedTree, err)
	}
	return ErrConflict
}

func treeDigestAt(home *fileutil.Directory, name string) (string, error) {
	dir, err := home.OpenDirectory(name)
	if err != nil {
		return "", err
	}
	defer closeImportFile(dir)
	return treeDigest(dir)
}

func treeDigest(dir *fileutil.Directory) (string, error) {
	names, err := dir.ReadDir()
	if err != nil {
		return "", err
	}
	slices.Sort(names)
	sum := sha256.New()
	for _, name := range names {
		digest, err := childDigest(dir, name)
		if err != nil {
			return "", err
		}
		if _, err := fmt.Fprintf(sum, "%d:%s:%s", len(name), name, digest); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

func childDigest(dir *fileutil.Directory, name string) (string, error) {
	child, err := dir.OpenDirectory(name)
	if err == nil {
		defer closeImportFile(child)
		digest, err := treeDigest(child)
		return "dir:" + digest, err
	}
	if !errors.Is(err, fileutil.ErrNotDirectory) {
		return "", err
	}
	file, err := dir.OpenRegularFile(name)
	if err != nil {
		return "", err
	}
	defer closeImportFile(file)
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("file:%o:%x", info.Mode().Perm(), sum.Sum(nil)), nil
}
