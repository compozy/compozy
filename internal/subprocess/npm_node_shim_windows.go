//go:build windows

package subprocess

import (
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

func resolveWindowsNPMNodeShim(shimPath, dir string, env []string) (node, script string, ok bool) {
	pathExt, _ := LookupEnv(env, "PATHEXT")
	// Keep the batch path if the shim would change the child's PATHEXT.
	if strings.Contains(strings.ToUpper(pathExt), ";.JS;") {
		return "", "", false
	}
	data, _, err := fileutil.ReadRegularFile(shimPath, maxNPMNodeShimBytes)
	if err != nil {
		return "", "", false
	}
	shim := strings.ReplaceAll(string(data), "\r\n", "\n")
	target, ok := strings.CutPrefix(shim, npmNodeShimPrefix)
	if !ok {
		return "", "", false
	}
	target, ok = strings.CutSuffix(target, npmNodeShimSuffix)
	if !ok {
		return "", "", false
	}

	shimDir := filepath.Dir(shimPath)
	// Local npm installs put the shim in .bin beside the package directory.
	scriptDir := shimDir
	if parentTarget, relativeToParent := strings.CutPrefix(target, `..\`); relativeToParent {
		target = parentTarget
		scriptDir = filepath.Dir(shimDir)
	}
	if !filepath.IsLocal(target) || filepath.Clean(target) != target || strings.ContainsAny(target, "\"%!\x00\r\n") {
		return "", "", false
	}
	script = filepath.Join(scriptDir, target)
	info, err := os.Stat(script)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", false
	}
	node, ok = resolveWindowsShimNode(shimDir, dir, pathExt, env)
	return node, script, ok
}

func resolveWindowsShimNode(shimDir, dir, pathExt string, env []string) (string, bool) {
	adjacent := filepath.Join(shimDir, "node.exe")
	info, err := os.Stat(adjacent)
	if err == nil {
		return adjacent, info.Mode().IsRegular()
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	base, err := executableSearchBase(dir)
	if err != nil {
		return "", false
	}
	// cmd.exe can prefer a current-directory executable over PATH.
	if _, err := resolveExecutableCandidate("node", pathExt, base); !errors.Is(err, errExecutableCandidateMissing) {
		return "", false
	}
	node, err := ResolveExecutable("node", env, base)
	if err != nil || !strings.EqualFold(filepath.Ext(node), ".exe") {
		return "", false
	}
	info, err = os.Stat(node)
	return node, err == nil && info.Mode().IsRegular()
}
