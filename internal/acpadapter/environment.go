package acpadapter

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/compozy/compozy/internal/subprocess"
)

const npmConfigLimit = 1 << 20

// npmProxySettings are the only .npmrc settings that a provider client also reads.
// npx exports them to its child, so a direct start must do the same.
var npmProxySettings = map[string]string{
	"proxy": "npm_config_proxy", "https-proxy": "npm_config_https_proxy", "noproxy": "npm_config_noproxy",
}

var npmReference = regexp.MustCompile(`\$\{[^}]+\}`)

// LaunchEnvironment adds what an adapter gets from npx: the executables of the
// project and of its parent directories, and the proxy settings of npm.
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
	for name, value := range npmProxies(env, cwd) {
		if _, ok := subprocess.LookupEnv(env, name); !ok {
			next = subprocess.SetEnvValue(next, name, value)
		}
	}
	return next
}

// npmProxies reads the user file and then the project file, which wins in npm.
func npmProxies(env []string, cwd string) map[string]string {
	user, ok := subprocess.LookupEnv(env, "npm_config_userconfig")
	if !ok || user == "" {
		home, _ := subprocess.LookupEnv(env, "HOME")
		if home == "" {
			home, _ = subprocess.LookupEnv(env, "USERPROFILE")
		}
		if home != "" {
			user = filepath.Join(home, ".npmrc")
		}
	}
	found := make(map[string]string)
	for _, file := range []string{user, filepath.Join(cwd, ".npmrc")} {
		if !filepath.IsAbs(file) {
			continue
		}
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() > npmConfigLimit {
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		lines := bufio.NewScanner(bytes.NewReader(data))
		for lines.Scan() {
			key, value, ok := strings.Cut(lines.Text(), "=")
			name, known := npmProxySettings[strings.TrimSpace(key)]
			if !ok || !known {
				continue
			}
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			value = npmReference.ReplaceAllStringFunc(value, func(reference string) string {
				if resolved, ok := subprocess.LookupEnv(env, reference[2:len(reference)-1]); ok {
					return resolved
				}
				return reference
			})
			if value != "" && value != "null" {
				found[name] = value
			}
		}
	}
	return found
}
