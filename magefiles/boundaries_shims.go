//go:build mage

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Masterminds/semver/v3"
	"github.com/compozy/compozy/internal/retired"
)

// ReleaseShims checks the prospective version supplied by the release planner.
func ReleaseShims(version string) error {
	paths, err := listTrackedFiles(".")
	if err != nil {
		return err
	}
	return inspectReleaseShims(".", version, paths, retired.CompatibilityShims())
}

type shimDeadline struct {
	path    string
	version string
}

func inspectReleaseShims(root, candidate string, paths []string, shims []retired.Shim) error {
	release, err := semver.StrictNewVersion(strings.TrimPrefix(candidate, "v"))
	if err != nil {
		return fmt.Errorf("invalid release candidate %q: %w", candidate, err)
	}
	deadlines, problems := inspectShimRegistry(root, release, shims)
	for _, path := range paths {
		path = filepath.ToSlash(path)
		if !isProductionSourcePath(path) || strings.Contains(path, ".stories.") ||
			strings.Contains(path, ".proto.") ||
			strings.HasPrefix(path, "web/src/drafts/") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return fmt.Errorf("read shim source %s: %w", path, err)
		}
		if !isGeneratedSource(data) {
			problems = append(problems, unregisteredShimComments(path, data, deadlines)...)
		}
	}
	return errors.Join(problems...)
}

func inspectShimRegistry(root string, release *semver.Version, shims []retired.Shim) (map[shimDeadline]bool, []error) {
	deadlines := make(map[shimDeadline]bool)
	ids := make(map[string]bool)
	var problems []error
	for _, shim := range shims {
		if strings.TrimSpace(shim.ID) == "" || strings.TrimSpace(shim.Replacement) == "" ||
			len(shim.Files) == 0 || ids[shim.ID] {
			problems = append(
				problems,
				fmt.Errorf("shim %q needs a unique ID, a replacement and source files", shim.ID),
			)
			continue
		}
		ids[shim.ID] = true
		if err := checkShimExpiry(shim, release); err != nil {
			problems = append(problems, err)
		}
		for _, file := range shim.Files {
			if !filepath.IsLocal(file) || !isProductionSourcePath(file) {
				problems = append(problems, fmt.Errorf("shim %s has an invalid source path %q", shim.ID, file))
				continue
			}
			info, err := os.Stat(filepath.Join(root, filepath.FromSlash(file)))
			if err != nil || !info.Mode().IsRegular() {
				problems = append(problems, fmt.Errorf("shim %s must name an existing source file: %s", shim.ID, file))
			}
			if shim.Regime == retired.PublicShim {
				deadlines[shimDeadline{file, shim.Removal}] = true
			}
		}
	}
	return deadlines, problems
}

func checkShimExpiry(shim retired.Shim, candidate *semver.Version) error {
	switch shim.Regime {
	case retired.UserStateShim:
		if shim.Removal != "" {
			return fmt.Errorf("user-state shim %s cannot have a removal release", shim.ID)
		}
	case retired.PublicShim:
		due, err := semver.StrictNewVersion(strings.TrimPrefix(shim.Removal, "v"))
		if err != nil || !strings.HasPrefix(shim.Removal, "v") {
			return fmt.Errorf("public shim %s needs a removal release in vX.Y.Z format", shim.ID)
		}
		if !candidate.LessThan(due) {
			return fmt.Errorf("public shim %s in %s expires in %s, before or at v%s. %s",
				shim.ID, strings.Join(shim.Files, ", "), shim.Removal, candidate, shim.Replacement)
		}
	default:
		return fmt.Errorf("shim %s has an unknown regime %q", shim.ID, shim.Regime)
	}
	return nil
}

// Accept the short marker and comments that name the code to remove.
var removalMarker = regexp.MustCompile(
	`(?i)\b(?:remove(?:d|s)?(?:[ \t]+[\w,./-]+){0,12}[ \t]+in|removal(?:[ \t]+in|:))[ \t]+(v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9-]+(?:\.[a-z0-9-]+)*)?)\b`,
)

func unregisteredShimComments(path string, data []byte, deadlines map[shimDeadline]bool) []error {
	var problems []error
	lineNo := 0
	for line := range bytes.Lines(data) {
		lineNo++
		comment := strings.TrimSpace(string(line))
		switch {
		case strings.HasPrefix(comment, "*"), strings.HasPrefix(comment, "/*"), strings.HasPrefix(comment, "#"):
		case strings.Contains(comment, "//"):
			_, comment, _ = strings.Cut(comment, "//")
		default:
			continue
		}
		for _, match := range removalMarker.FindAllStringSubmatch(comment, -1) {
			version := match[1]
			if !deadlines[shimDeadline{path, version}] {
				problems = append(problems, fmt.Errorf(
					"%s:%d: register the %s removal in internal/retired/shims.go", path, lineNo, version,
				))
			}
		}
	}
	return problems
}
