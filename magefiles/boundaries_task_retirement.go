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
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const retiredTaskPackagePath = compozyModulePath + "internal/task"

var liveTaskTableSQLPattern = regexp.MustCompile(
	`(?i)\b(?:FROM|INTO|UPDATE|JOIN|TABLE)\s+(?:IF\s+(?:NOT\s+)?EXISTS\s+)?(?:tasks|task_runs)\b`,
)

var retiredTaskHookFiles = []string{
	"internal/hooks/dispatch_tasks.go",
	"internal/hooks/dispatch_task_status.go",
	"internal/hooks/payloads_task_runs.go",
	"internal/hooks/async_clone_task_run.go",
	"internal/hooks/task_run_payload_context.go",
}

var retiredTaskHookSymbolPattern = regexp.MustCompile(
	`\b(?:DispatchTask(?:Blocked|Unblocked|NeedsAttention|Recovered|StatusChanged|Run[A-Za-z0-9_]*)|` +
		`taskRunFamilyHookEventDescriptors)\b`,
)

var taskRetirementScanRoots = []string{"cmd", "internal", "magefiles", "scripts", "sdk", "web/e2e"}

// taskRetirementBoundaryViolations enforces IT-032: internal/task is absent,
// no Go file imports internal/task, and no production code or SQL schema outside
// migrations, upgrade loaders, the archive reader, and internal/retired references
// live Task tables (tasks or task_runs).
func taskRetirementBoundaryViolations(root string) ([]string, error) {
	var violations []string
	if err := checkRetiredTaskDirAbsent(root, &violations); err != nil {
		return nil, err
	}
	importViolations, err := retiredTaskImportViolations(root)
	if err != nil {
		return nil, err
	}
	violations = append(violations, importViolations...)
	sqlViolations, err := liveTaskSQLViolations(root)
	if err != nil {
		return nil, err
	}
	violations = append(violations, sqlViolations...)
	hookViolations, err := retiredTaskHookViolations(root)
	if err != nil {
		return nil, err
	}
	violations = append(violations, hookViolations...)
	slices.Sort(violations)
	return violations, nil
}

func checkRetiredTaskDirAbsent(root string, violations *[]string) error {
	taskDir := filepath.Join(root, "internal", "task")
	_, err := os.Stat(taskDir)
	if err == nil {
		*violations = append(*violations, "internal/task directory must not exist (IT-032)")
		return nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("stat retired task directory %q: %w", taskDir, err)
}

func retiredTaskImportViolations(root string) ([]string, error) {
	fset := token.NewFileSet()
	var violations []string
	for _, relRoot := range taskRetirementScanRoots {
		scanRoot := filepath.Join(root, relRoot)
		if _, err := os.Stat(scanRoot); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("stat scan root %q: %w", scanRoot, err)
		}
		err := filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(path) != ".go" {
				return nil
			}
			importsRetired, err := goFileImportsRetiredTask(fset, path)
			if err != nil {
				return err
			}
			if importsRetired {
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					rel = path
				}
				violations = append(
					violations,
					fmt.Sprintf("%s imports retired %s (IT-032)", filepath.ToSlash(rel), retiredTaskPackagePath),
				)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return violations, nil
}

func goFileImportsRetiredTask(fset *token.FileSet, path string) (bool, error) {
	parsed, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		return false, fmt.Errorf("parse Go imports in %q: %w", path, err)
	}
	for _, spec := range parsed.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return false, fmt.Errorf("decode Go import in %q: %w", path, err)
		}
		if hasPackagePrefix(importPath, retiredTaskPackagePath) {
			return true, nil
		}
	}
	return false, nil
}

func liveTaskSQLViolations(root string) ([]string, error) {
	var violations []string
	for _, relRoot := range []string{"cmd", "internal", "scripts", "sdk", "web/e2e"} {
		scanRoot := filepath.Join(root, relRoot)
		if _, err := os.Stat(scanRoot); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, fmt.Errorf("stat SQL scan root %q: %w", scanRoot, err)
		}
		err := filepath.WalkDir(scanRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if entry.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			slashRel := filepath.ToSlash(rel)
			if isAllowedTaskSQLPath(slashRel) {
				return nil
			}
			ext := filepath.Ext(path)
			if (ext != ".go" && ext != ".sql") || strings.HasSuffix(slashRel, "_test.go") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read %q: %w", path, err)
			}
			if liveTaskTableSQLPattern.Match(data) {
				msg := fmt.Sprintf(
					"%s references live Task SQL tables outside allowed retirement "+
						"boundaries (IT-032)",
					slashRel,
				)
				violations = append(violations, msg)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return violations, nil
}

func isAllowedTaskSQLPath(slashRel string) bool {
	if hasPackagePrefix(slashRel, "internal/store/globaldb/schema/migrations") ||
		hasPackagePrefix(slashRel, "internal/taskarchive") ||
		hasPackagePrefix(slashRel, "internal/retired") {
		return true
	}
	return strings.HasPrefix(slashRel, "internal/store/globaldb/upgrade")
}

func retiredTaskHookViolations(root string) ([]string, error) {
	var violations []string
	for _, rel := range retiredTaskHookFiles {
		abs := filepath.Join(root, filepath.FromSlash(rel))
		_, err := os.Stat(abs)
		if err == nil {
			violations = append(violations, fmt.Sprintf("%s must not exist (IT-032)", rel))
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat retired task hook file %q: %w", abs, err)
		}
	}
	hooksDir := filepath.Join(root, "internal", "hooks")
	if _, err := os.Stat(hooksDir); errors.Is(err, os.ErrNotExist) {
		return violations, nil
	} else if err != nil {
		return nil, fmt.Errorf("stat hooks directory %q: %w", hooksDir, err)
	}
	err := filepath.WalkDir(hooksDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		slashRel := filepath.ToSlash(rel)
		if slices.Contains(retiredTaskHookFiles, slashRel) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %q: %w", path, err)
		}
		if retiredTaskHookSymbolPattern.Match(data) {
			violations = append(
				violations,
				fmt.Sprintf("%s references retired Task hook dispatcher or descriptor (IT-032)", slashRel),
			)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return violations, nil
}
