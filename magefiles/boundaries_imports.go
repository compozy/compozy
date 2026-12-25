//go:build mage

package main

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func productionFilesImportingOutsideLeaf(
	root string,
	allowed map[string]struct{},
	allowedByFile map[string]string,
) ([]string, error) {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	fset := token.NewFileSet()
	files := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse Go imports in %q: %w", path, err)
		}
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode Go import in %q: %w", path, err)
			}
			if isStandardLibraryImport(importPath) {
				continue
			}
			if _, ok := allowed[importPath]; ok {
				continue
			}
			if allowedByFile != nil {
				relative, err := filepath.Rel(root, path)
				if err != nil {
					return err
				}
				if allowedByFile[relative] == importPath {
					continue
				}
			}
			files = append(files, path)
			break
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}

func isStandardLibraryImport(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

func filesImporting(root string, target string) ([]string, error) {
	return filesImportingMatching(root, func(importPath string) bool {
		return importPath == target
	})
}

func filesImportingPrefix(root string, target string) ([]string, error) {
	return filesImportingMatching(root, func(importPath string) bool {
		return importPath == target || strings.HasPrefix(importPath, target+"/")
	})
}

func filesImportingMatching(root string, matches func(string) bool) ([]string, error) {
	fset := token.NewFileSet()
	files := make([]string, 0)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse Go imports in %q: %w", path, err)
		}
		for _, spec := range parsed.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("decode Go import in %q: %w", path, err)
			}
			if matches(importPath) {
				files = append(files, path)
				break
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(files)
	return files, nil
}
