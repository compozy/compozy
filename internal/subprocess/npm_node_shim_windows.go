//go:build windows

package subprocess

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/compozy/compozy/internal/fileutil"
)

const maxNPMNodeShimBytes = 4096

// Match the complete npm/cmd-shim template for a Node script with no fixed arguments or variables.
const npmNodeShimPrefix = `@ECHO off
GOTO start
:find_dp0
SET dp0=%~dp0
EXIT /b
:start
SETLOCAL
CALL :find_dp0

IF EXIST "%dp0%\node.exe" (
  SET "_prog=%dp0%\node.exe"
) ELSE (
  SET "_prog=node"
)

endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & set PATHEXT=%PATHEXT:;.JS;=;% & "%_prog%"  "%dp0%\`

const npmNodeShimSuffix = `" %*` + "\n"

func resolveWindowsNPMNodeShim(
	ctx context.Context,
	shimPath, dir string,
	env []string,
) (node, script string, err error) {
	pathExt, _ := LookupEnv(env, "PATHEXT")
	// Keep the batch path if the shim would change the child's PATHEXT.
	if strings.Contains(strings.ToUpper(pathExt), ";.JS;") {
		return "", "", nil
	}
	data, _, err := fileutil.ReadRegularFile(shimPath, maxNPMNodeShimBytes)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", "", ctxErr
	}
	if err != nil {
		return "", "", nil
	}
	shim := strings.ReplaceAll(string(data), "\r\n", "\n")
	target, ok := strings.CutPrefix(shim, npmNodeShimPrefix)
	if !ok {
		return "", "", nil
	}
	target, ok = strings.CutSuffix(target, npmNodeShimSuffix)
	if !ok {
		return "", "", nil
	}

	shimDir := filepath.Dir(shimPath)
	// Local npm installs put the shim in .bin beside the package directory.
	scriptDir := shimDir
	if parentTarget, relativeToParent := strings.CutPrefix(target, `..\`); relativeToParent {
		target = parentTarget
		scriptDir = filepath.Dir(shimDir)
	}
	if !filepath.IsLocal(target) || filepath.Clean(target) != target || strings.ContainsAny(target, "\"%!\x00\r\n") {
		return "", "", nil
	}
	script = filepath.Join(scriptDir, target)
	info, err := os.Stat(script)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", "", ctxErr
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", "", nil
	}
	node, err = resolveWindowsShimNode(ctx, shimDir, dir, pathExt, env)
	return node, script, err
}

func resolveWindowsShimNode(ctx context.Context, shimDir, dir, pathExt string, env []string) (string, error) {
	adjacent := filepath.Join(shimDir, "node.exe")
	info, err := os.Stat(adjacent)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err == nil {
		if !info.Mode().IsRegular() {
			return "", nil
		}
		return adjacent, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	base, err := executableSearchBase(dir)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil {
		return "", nil
	}
	// cmd.exe can prefer a current-directory executable over PATH.
	_, err = resolveExecutableCandidate("node", pathExt, base)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if !errors.Is(err, errExecutableCandidateMissing) {
		return "", nil
	}
	node, err := ResolveExecutable("node", env, base)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", ctxErr
	}
	if err != nil || !strings.EqualFold(filepath.Ext(node), ".exe") {
		return "", nil
	}
	info, err = os.Stat(node)
	if err != nil || !info.Mode().IsRegular() {
		return "", ctx.Err()
	}
	return node, ctx.Err()
}
