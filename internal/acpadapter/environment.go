package acpadapter

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/subprocess"
)

const npmConfigLimit = 1 << 20

const npmNodeOptions = "node-options"

// npmExports are the npm settings that also reach the program that npx starts.
// npx exports each one under this name, so a direct start must do the same.
var npmExports = map[string]string{
	"proxy": "npm_config_proxy", "https-proxy": "npm_config_https_proxy", "noproxy": "npm_config_noproxy",
	npmNodeOptions: "NODE_OPTIONS",
}

var (
	npmReference = regexp.MustCompile(`\$\{[^}]+\}`)
	// An unquoted value ends at a comment. A backslash escapes the comment sign.
	npmUnquoted = regexp.MustCompile(`^(?:\\.|[^\\;#])*\\?`)
	npmEscape   = regexp.MustCompile(`\\([\\;#])`)
)

// LaunchEnvironment adds what an adapter gets from npx: the executables of the
// project and of its parent directories, the proxy settings of npm, and the Node
// options of npm. As in npm, these Node options replace NODE_OPTIONS of the caller.
func LaunchEnvironment(env []string, cwd string) []string {
	var bins []string
	for dir := cwd; filepath.IsAbs(dir); dir = filepath.Dir(dir) {
		bins = append(bins, filepath.Join(dir, modulesDir, ".bin"))
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if current, ok := subprocess.LookupEnv(env, "PATH"); ok && current != "" {
		bins = append(bins, current)
	}
	next := subprocess.SetEnvValue(env, "PATH", strings.Join(bins, string(os.PathListSeparator)))
	files := npmFileSettings(env, cwd)
	for key, name := range npmExports {
		value := npmEnvironment(env, key)
		if value == "" {
			value = files[key]
		} else if key != npmNodeOptions {
			// The adapter inherits this setting of the caller.
			continue
		}
		if value != "" {
			next = subprocess.SetEnvValue(next, name, value)
		}
	}
	return next
}

// npmEnvironment reads one setting from the environment as npm does: it ignores
// the letter case of the name and an empty value.
func npmEnvironment(env []string, key string) string {
	for _, entry := range slices.Backward(env) {
		name, value, _ := strings.Cut(entry, "=")
		if value != "" && strings.ReplaceAll(strings.ToLower(name), "_", "-") == "npm-config-"+key {
			return value
		}
	}
	return ""
}

func npmGlobalConfig(env []string, cwd string, user map[string]string) string {
	if file := cmp.Or(npmEnvironment(env, "globalconfig"), user["globalconfig"]); file != "" {
		return file
	}
	prefix := cmp.Or(npmEnvironment(env, "prefix"), user["prefix"])
	if prefix == "" {
		if node, err := subprocess.ResolveExecutable("node", env, cwd); err == nil {
			prefix = filepath.Dir(node)
			if runtime.GOOS != "windows" {
				prefix = filepath.Dir(prefix)
			}
		}
	}
	if !filepath.IsAbs(prefix) {
		return ""
	}
	return filepath.Join(prefix, "etc", "npmrc")
}

// npmFileSettings reads the global, user and project files in npm precedence order.
func npmFileSettings(env []string, cwd string) map[string]string {
	user := npmEnvironment(env, "userconfig")
	if user == "" {
		home, _ := subprocess.LookupEnv(env, "HOME")
		if home == "" {
			home, _ = subprocess.LookupEnv(env, "USERPROFILE")
		}
		if home != "" {
			user = filepath.Join(home, ".npmrc")
		}
	}
	// The user can select a global file or its prefix. Project settings cannot change this path.
	settings := readNPMSettings(env, user)
	found := readNPMSettings(env, npmGlobalConfig(env, cwd, settings))
	maps.Copy(found, settings)
	maps.Copy(found, readNPMSettings(env, filepath.Join(cwd, ".npmrc")))
	return found
}

func readNPMSettings(env []string, file string) map[string]string {
	found := make(map[string]string)
	if !filepath.IsAbs(file) {
		return found
	}
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > npmConfigLimit {
		return found
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return found
	}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, npmConfigLimit+1)
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		key = strings.TrimSpace(key)
		if _, known := npmExports[key]; !ok || (!known && key != "prefix" && key != "globalconfig") {
			continue
		}
		value = npmReference.ReplaceAllStringFunc(npmFileValue(value), func(reference string) string {
			if resolved, ok := subprocess.LookupEnv(env, reference[2:len(reference)-1]); ok {
				return resolved
			}
			return reference
		})
		// A blank setting clears the value in a lower-priority file.
		if value == "null" {
			value = ""
		}
		found[key] = value
	}
	return found
}

// npmFileValue removes the quotes or the comment of a value in an .npmrc file.
func npmFileValue(text string) string {
	text = strings.TrimSpace(text)
	if len(text) < 2 || text[0] != text[len(text)-1] || (text[0] != '"' && text[0] != '\'') {
		return strings.TrimSpace(npmEscape.ReplaceAllString(npmUnquoted.FindString(text), "$1"))
	}
	var value string
	if text[0] == '"' && json.Unmarshal([]byte(text), &value) == nil {
		return value
	}
	return text[1 : len(text)-1]
}
