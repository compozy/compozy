package terminal

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/execabs"
)

const userProfileEnv = "USERPROFILE"

// Ask Git to resolve includes, linked worktrees and subsection names without returning values.
func inspectionGitConfig(path, cwd string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// #nosec G204 -- The executable passed inspectionExecutable. All arguments are fixed.
	cmd := execabs.CommandContext(ctx, path, "--no-pager", "config", "--includes", "--name-only", "--null", "--list")
	cmd.Dir = cwd
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0"}
	for _, key := range []string{"SystemRoot", homeEnv, userProfileEnv} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	var keys inspectionKeys
	cmd.Stdout = &keys
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return false
	}
	for key := range strings.SplitSeq(strings.ToLower(keys.buf.String()), "\x00") {
		switch key {
		case "core.fsmonitor",
			"diff.external",
			"core.sshcommand",
			"core.worktree",
			"gpg.program",
			"log.showsignature",
			"core.pager":
			return false
		}
		section, _, _ := strings.Cut(key, ".")
		if section == "pager" ||
			section == "filter" &&
				(strings.HasSuffix(key, ".process") || strings.HasSuffix(key, ".clean") || strings.HasSuffix(key, ".smudge")) ||
			section == "diff" && (strings.HasSuffix(key, ".command") || strings.HasSuffix(key, ".textconv")) {
			return false
		}
	}
	return true
}

type inspectionKeys struct{ buf bytes.Buffer }

func (k *inspectionKeys) Write(p []byte) (int, error) {
	if k.buf.Len()+len(p) > 1<<20 {
		return 0, io.ErrShortBuffer
	}
	return k.buf.Write(p)
}

// ApplyInspectionEnvironment pins command resolution after workspace environment declarations.
func ApplyInspectionEnvironment(spec *ProcSpec) {
	spec.Argv = slices.Clone(spec.Argv)
	if len(spec.Argv) > 0 {
		path, ok := inspectionExecutable(spec.Argv[0], spec.Cwd, []string{spec.Cwd})
		if !ok {
			path = ""
		}
		spec.Argv[0] = path
	}
	if spec.Env == nil {
		spec.Env = make(map[string]string)
	}
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if inspectionOverride(name) {
			spec.UnsetEnv = append(spec.UnsetEnv, name)
		}
	}
	for name := range spec.Env {
		if inspectionOverride(name) {
			delete(spec.Env, name)
		}
	}
	spec.Env["PATH"] = os.Getenv("PATH")
	for _, name := range []string{homeEnv, userProfileEnv, "XDG_CONFIG_HOME"} {
		if value := os.Getenv(name); value != "" {
			spec.Env[name] = value
		}
	}
	spec.Env["GIT_CONFIG_GLOBAL"] = os.DevNull
	spec.Env["GIT_CONFIG_NOSYSTEM"] = "1"
	spec.Env["GIT_OPTIONAL_LOCKS"] = "0"
	spec.Env["GIT_NO_LAZY_FETCH"] = "1"
	spec.Env["GIT_TERMINAL_PROMPT"] = "0"
	spec.Env["GIT_PAGER"] = catExecutable
	spec.Env["GH_PAGER"] = catExecutable
	spec.Env["GH_PROMPT_DISABLED"] = "1"
	spec.Env["GIT_ALLOW_PROTOCOL"] = ""
	spec.Env["GIT_CONFIG_COUNT"] = "4"
	spec.Env["GIT_CONFIG_KEY_0"] = "core.fsmonitor"
	spec.Env["GIT_CONFIG_VALUE_0"] = "false"
	spec.Env["GIT_CONFIG_KEY_1"] = "core.hooksPath"
	spec.Env["GIT_CONFIG_VALUE_1"] = os.DevNull
	spec.Env["GIT_CONFIG_KEY_2"] = "diff.ignoreSubmodules"
	spec.Env["GIT_CONFIG_VALUE_2"] = "all"
	spec.Env["GIT_CONFIG_KEY_3"] = "log.showSignature"
	spec.Env["GIT_CONFIG_VALUE_3"] = "false"
}

func inspectionOverride(name string) bool {
	key := strings.ToUpper(name)
	for _, prefix := range []string{"GIT_", "LD_", "DYLD_", "BASH_FUNC_"} {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	switch key {
	case "PATH",
		homeEnv,
		"XDG_CONFIG_HOME",
		userProfileEnv,
		"PAGER",
		"GH_PAGER",
		"GH_CONFIG_DIR",
		"RIPGREP_CONFIG_PATH",
		"GREP_OPTIONS",
		"MAGIC",
		"BASH_ENV",
		"ENV",
		"SHELLOPTS",
		"NODE_OPTIONS",
		"MAKEFLAGS",
		"MAKEFILES",
		"PYTHONPATH",
		"PYTHONHOME",
		"PERL5OPT",
		"RUBYOPT",
		"JAVA_TOOL_OPTIONS",
		"JDK_JAVA_OPTIONS":
		return true
	}
	return false
}
