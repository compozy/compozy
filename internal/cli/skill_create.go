package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"

	"github.com/compozy/compozy/internal/skills"
)

func createWorkspaceSkill(
	skillsRoot string,
	group string,
	skillName string,
) (skillDir string, skillFile string, err error) {
	if err := os.MkdirAll(skillsRoot, 0o755); err != nil {
		return "", "", wrapCLIError("cli: create skills directory %q", err, skillsRoot)
	}
	rootInfo, err := os.Lstat(skillsRoot)
	if err != nil {
		return "", "", wrapCLIError("cli: inspect skills directory %q", err, skillsRoot)
	}
	if rootInfo.Mode()&fs.ModeSymlink != 0 {
		return "", "", cliErrorf("cli: skills directory %q must not be a symlink", skillsRoot)
	}
	if _, err := fileutil.ResolvePathWithinRoot(skillsRoot, skillsRoot); err != nil {
		return "", "", wrapCLIError("cli: validate skills directory %q", err, skillsRoot)
	}

	groupDir, createdGroups, err := createSkillGroupDirectories(skillsRoot, group)
	if err != nil {
		return "", "", err
	}
	committed := false
	stagingDir := ""
	defer func() {
		if committed {
			return
		}
		cleanupErr := cleanupSkillCreate(stagingDir, createdGroups)
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()

	skillDir = filepath.Join(groupDir, skillName)
	if _, err := fileutil.ResolvePathWithinRoot(skillsRoot, skillDir); err != nil {
		return "", "", wrapCLIError("cli: validate skill directory %q", err, skillDir)
	}
	if _, err := os.Lstat(skillDir); err == nil {
		return "", "", cliErrorf("skill %q already exists at %s", skillName, skillDir)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", "", wrapCLIError("cli: inspect skill directory %q", err, skillDir)
	}

	stagingDir, err = os.MkdirTemp(skillsRoot, ".compozy-skill-create-*")
	if err != nil {
		return "", "", wrapCLIError("cli: create skill staging directory", err)
	}
	stagingFile := filepath.Join(stagingDir, skillMarkdownFileName)
	if err := os.WriteFile(stagingFile, []byte(defaultSkillTemplate(skillName)), 0o600); err != nil {
		return "", "", wrapCLIError("cli: write skill template %q", err, stagingFile)
	}
	if _, err := skills.ParseSkillFile(stagingFile); err != nil {
		return "", "", wrapCLIError("cli: validate generated skill %q", err, stagingFile)
	}
	if _, err := fileutil.ResolvePathWithinRoot(skillsRoot, skillDir); err != nil {
		return "", "", wrapCLIError("cli: validate skill directory %q before commit", err, skillDir)
	}
	if err := os.Chmod(stagingDir, 0o755); err != nil {
		return "", "", wrapCLIError("cli: set skill staging directory mode %q", err, stagingDir)
	}
	if err := os.Rename(stagingDir, skillDir); err != nil {
		return "", "", wrapCLIError("cli: commit skill directory %q", err, skillDir)
	}

	committed = true
	return skillDir, filepath.Join(skillDir, skillMarkdownFileName), nil
}

func createSkillGroupDirectories(skillsRoot string, group string) (groupDir string, created []string, err error) {
	if group == "" {
		return skillsRoot, nil, nil
	}

	current := skillsRoot
	created = make([]string, 0, len(strings.Split(group, "/")))
	defer func() {
		if err == nil {
			return
		}
		cleanupErr := cleanupSkillCreate("", created)
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()
	for segment := range strings.SplitSeq(group, "/") {
		next := filepath.Join(current, segment)
		info, err := os.Lstat(next)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := os.Mkdir(next, 0o755); err != nil {
				return "", created, wrapCLIError("cli: create skill group directory %q", err, next)
			}
			created = append(created, next)
		case err != nil:
			return "", created, wrapCLIError("cli: inspect skill group directory %q", err, next)
		case info.Mode()&fs.ModeSymlink != 0:
			return "", created, cliErrorf("cli: skill group directory %q must not be a symlink", next)
		case !info.IsDir():
			return "", created, cliErrorf("cli: skill group path %q is not a directory", next)
		}
		if _, err := fileutil.ResolvePathWithinRoot(skillsRoot, next); err != nil {
			return "", created, wrapCLIError("cli: validate skill group directory %q", err, next)
		}
		current = next
	}
	return current, created, nil
}

func cleanupSkillCreate(stagingDir string, createdGroups []string) error {
	var cleanupErr error
	if stagingDir != "" {
		if err := os.RemoveAll(stagingDir); err != nil {
			cleanupErr = errors.Join(
				cleanupErr,
				wrapCLIError("cli: remove skill staging directory %q", err, stagingDir),
			)
		}
	}
	for _, groupDir := range slices.Backward(createdGroups) {
		if err := os.Remove(groupDir); err != nil && !errors.Is(err, fs.ErrNotExist) {
			cleanupErr = errors.Join(
				cleanupErr,
				wrapCLIError("cli: remove empty skill group directory %q", err, groupDir),
			)
		}
	}
	return cleanupErr
}
