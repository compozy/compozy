//go:build mage

package main

import (
	"cmp"
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

type dependencyClosureRule struct {
	root              string
	allowedPrefixes   []string
	forbiddenExact    []string
	forbiddenPrefixes []string
}

type dependencyClosureViolation struct {
	root       string
	dependency string
}

var subprocessDependencyClosureRules = []dependencyClosureRule{
	{
		root: "./internal/subprocess",
		forbiddenPrefixes: []string{
			compozyModulePath + "internal/store",
			compozyModulePath + "internal/resources",
			compozyModulePath + "internal/session",
			compozyModulePath + "internal/automation",
			compozyModulePath + "internal/observe",
			compozyModulePath + "internal/extension",
			compozyModulePath + "internal/daemon",
		},
	},
}

func listPackageDependencies(ctx context.Context, root string) ([]string, error) {
	command := exec.CommandContext(ctx, "go", "list", "-deps", root)
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go list -deps %s: %w: %s", root, err, strings.TrimSpace(string(output)))
	}
	dependencies := strings.Fields(string(output))
	slices.Sort(dependencies)
	return dependencies, nil
}

func inspectDependencyClosures(
	ctx context.Context,
	rules []dependencyClosureRule,
	listDependencies func(context.Context, string) ([]string, error),
) ([]dependencyClosureViolation, error) {
	violations := make([]dependencyClosureViolation, 0)
	for _, rule := range rules {
		dependencies, err := listDependencies(ctx, rule.root)
		if err != nil {
			return nil, fmt.Errorf("list dependencies for %q: %w", rule.root, err)
		}
		selfPath := compozyModulePath + strings.TrimPrefix(rule.root, "./")
		for _, dependency := range dependencies {
			if dependency == selfPath {
				continue
			}
			if !dependencyForbiddenByClosureRule(dependency, rule) {
				continue
			}
			violations = append(violations, dependencyClosureViolation{
				root: rule.root, dependency: dependency,
			})
		}
	}
	slices.SortFunc(violations, func(a, b dependencyClosureViolation) int {
		return cmp.Or(cmp.Compare(a.root, b.root), cmp.Compare(a.dependency, b.dependency))
	})
	return violations, nil
}

func dependencyForbiddenByClosureRule(dependency string, rule dependencyClosureRule) bool {
	for _, prefix := range rule.allowedPrefixes {
		if dependency == prefix || strings.HasPrefix(dependency, prefix+"/") {
			return false
		}
	}
	if slices.Contains(rule.forbiddenExact, dependency) {
		return true
	}
	for _, prefix := range rule.forbiddenPrefixes {
		if dependency == prefix || strings.HasPrefix(dependency, prefix+"/") {
			return true
		}
	}
	return false
}
