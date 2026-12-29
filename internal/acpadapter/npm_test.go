package acpadapter

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/compozy/compozy/internal/subprocess"
)

func TestNPMRegistryAnswers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake npm is a shell script")
	}
	// npm prints a bare string when a list or an object has only one value.
	answers := map[string]string{
		"pi-acp":       `{"versions":["1.0.0","1.1.0"],"time":{"created":"2026-01-01T00:00:00Z","1.0.0":"2026-01-01T00:00:00Z","1.1.0":"bad"},"dist-tags":{"latest":"1.0.0"}}`,
		"pi-acp@1.0.0": `"1.0.0"`,
		"pi-acp@1.1.0": `{"version":"1.1.0","deprecated":"use 1.2.0"}`,
		"pi-acp@1.2.0": `"1.1.0"`,
	}
	bin := t.TempDir()
	var script strings.Builder
	// Finish writing the executable before any parallel child can inherit a writable descriptor.
	// Each install records its arguments in its own temporary working directory.
	script.WriteString(`#!/bin/sh
case "$1" in
install|ci) echo "$@" > arguments; exit 0 ;;
esac
case "$2" in
`)
	for spec, answer := range answers {
		script.WriteString(spec + ") echo '" + answer + "' ;;\n")
	}
	script.WriteString("*) exit 1 ;;\nesac\n")
	if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(script.String()), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Parallel()
	client := npmCLI{
		environment: func() []string { return []string{"PATH=" + bin} },
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	t.Run("Should read the releases that have a publish time", func(t *testing.T) {
		t.Parallel()
		releases, err := client.releases(t.Context(), "pi-acp")
		if err != nil {
			t.Fatalf("releases() error = %v", err)
		}
		if releases.latest != "1.0.0" || len(releases.releases) != 1 || releases.releases[0].version != "1.0.0" {
			t.Fatalf("releases() = %v, want only 1.0.0", releases)
		}
	})
	for version, want := range map[string]bool{"1.0.0": false, "1.1.0": true} {
		t.Run("Should read the deprecation of "+version, func(t *testing.T) {
			t.Parallel()
			got, err := client.deprecated(t.Context(), "pi-acp", version)
			if err != nil || got != want {
				t.Fatalf("deprecated() = %v, %v, want %v", got, err, want)
			}
		})
	}
	t.Run("Should reject an answer for another version", func(t *testing.T) {
		t.Parallel()
		if _, err := client.deprecated(t.Context(), "pi-acp", "1.2.0"); err == nil {
			t.Fatal("deprecated() accepted another version")
		}
	})
	t.Run("Should stop the output read when a detached child keeps the output open", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			output, _ := io.Pipe()
			read := make(chan error, 1)
			go func() {
				_, err := io.Copy(io.Discard, output)
				read <- err
			}()
			if err := drainNPMOutput(output, read); !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("drainNPMOutput() error = %v, want io.ErrClosedPipe", err)
			}
		})
	})
	t.Run("Should trust the npm cache only for a locked install", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for want, req := range map[string]installRequest{
			"ci --prefer-offline ":     {locked: true},
			"install --prefer-online ": {},
		} {
			if err := client.install(t.Context(), dir, req); err != nil {
				t.Fatalf("install() error = %v", err)
			}
			arguments, err := os.ReadFile(filepath.Join(dir, "arguments"))
			if err != nil {
				t.Fatal(err)
			}
			if got := string(arguments); !strings.HasPrefix(got, want) || strings.Count(got, "--prefer") != 1 {
				t.Errorf("npm arguments = %q, want %q first", got, want)
			}
		}
	})
	t.Run("Should own the lockfile settings and leave the version policy to the user", func(t *testing.T) {
		t.Parallel()
		// npm reads a flag before an .npmrc file.
		dir := t.TempDir()
		if err := client.install(t.Context(), dir, installRequest{}); err != nil {
			t.Fatalf("install() error = %v", err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "arguments"))
		if err != nil {
			t.Fatal(err)
		}
		arguments := strings.Fields(string(data))
		for _, want := range []string{"--save=true", "--package-lock=true", "--package-lock-only=false"} {
			if !slices.Contains(arguments, want) {
				t.Errorf("npm arguments = %v, want %s", arguments, want)
			}
		}
		for _, argument := range arguments {
			if strings.HasPrefix(argument, "--before") || strings.HasPrefix(argument, "--min-release-age") {
				t.Errorf("npm argument %s overrides the version policy of the user", argument)
			}
		}
	})
	t.Run("Should report an npm failure", func(t *testing.T) {
		t.Parallel()
		if _, err := client.releases(t.Context(), "unknown"); err == nil {
			t.Fatal("releases() accepted a failed npm")
		}
	})
}

func TestLocalNPMEnvironment(t *testing.T) {
	t.Parallel()

	t.Run("Should drop only the settings that move an install", func(t *testing.T) {
		t.Parallel()
		keep := []string{"PATH=/bin", "npm_config_registry=https://npm.example", "npm_config_cafile=/ca.pem"}
		env := append(
			slices.Clone(keep),
			"npm_config_prefix=/usr",
			"NPM_CONFIG_GLOBAL=true",
			"npm_config_omit=dev",
			"npm_config_dry-run=true",
			"INIT_CWD=/repo",
		)
		if got := localNPMEnvironment(env); !slices.Equal(got, keep) {
			t.Fatalf("localNPMEnvironment() = %v, want %v", got, keep)
		}
	})
}

func TestLaunchEnvironment(t *testing.T) {
	t.Parallel()

	home, project := t.TempDir(), t.TempDir()
	cwd := filepath.Join(project, "packages", "app")
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		filepath.Join(home, ".npmrc"): "registry=https://npm.example\n" +
			"proxy = http://user:${PROXY_SECRET}@proxy.example\nhttps-proxy=http://home.example\nnoproxy=${UNKNOWN}\n",
		filepath.Join(cwd, ".npmrc"): "https-proxy=\"http://project.example\"\n",
	} {
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	base := []string{"PATH=/bin", "HOME=" + home, "PROXY_SECRET=pa$$word"}

	t.Run("Should put the project executables before PATH", func(t *testing.T) {
		t.Parallel()
		value, _ := subprocess.LookupEnv(LaunchEnvironment(base, cwd), "PATH")
		got := filepath.SplitList(value)
		want := []string{
			filepath.Join(cwd, "node_modules", ".bin"),
			filepath.Join(project, "packages", "node_modules", ".bin"),
			filepath.Join(project, "node_modules", ".bin"),
		}
		if len(got) <= len(want) || !slices.Equal(got[:len(want)], want) || got[len(got)-1] != "/bin" {
			t.Fatalf("PATH = %v, want %v first and /bin last", got, want)
		}
	})

	t.Run("Should export the proxy settings that npx exports", func(t *testing.T) {
		t.Parallel()
		env := LaunchEnvironment(base, cwd)
		for name, want := range map[string]string{
			"npm_config_proxy":       "http://user:pa$$word@proxy.example",
			"npm_config_https_proxy": "http://project.example",
			"npm_config_noproxy":     "${UNKNOWN}",
		} {
			if got, _ := subprocess.LookupEnv(env, name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		if _, ok := subprocess.LookupEnv(env, "npm_config_registry"); ok {
			t.Error("the registry setting reached the adapter")
		}
	})

	t.Run("Should honor the global proxy before user and project overrides", func(t *testing.T) {
		t.Parallel()
		global := filepath.Join(t.TempDir(), "npmrc")
		if err := os.WriteFile(
			global,
			[]byte("proxy=http://global.example\nhttps-proxy=http://global.example\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		env := append(slices.Clone(base), "npm_config_globalconfig="+global)
		if got, _ := subprocess.LookupEnv(
			LaunchEnvironment([]string{"npm_config_globalconfig=" + global}, t.TempDir()),
			"npm_config_https_proxy",
		); got != "http://global.example" {
			t.Fatalf("global https proxy=%q", got)
		}
		if got, _ := subprocess.LookupEnv(
			LaunchEnvironment(env, cwd),
			"npm_config_https_proxy",
		); got != "http://project.example" {
			t.Fatalf("project https proxy=%q", got)
		}
		if got, _ := subprocess.LookupEnv(
			LaunchEnvironment(env, cwd),
			"npm_config_proxy",
		); got != "http://user:pa$$word@proxy.example" {
			t.Fatalf("user proxy=%q", got)
		}
	})
	t.Run("Should locate the global npmrc from the selected user prefix", func(t *testing.T) {
		t.Parallel()
		user, empty := filepath.Join(t.TempDir(), "custom-npmrc"), t.TempDir()
		userPrefix, envPrefix := t.TempDir(), t.TempDir()
		override := filepath.Join(t.TempDir(), "override")
		for file, value := range map[string]string{
			user: "prefix=${ADAPTER_ROOT}\n",
			filepath.Join(userPrefix, "etc", "npmrc"): "proxy=http://user-prefix.example\n",
			filepath.Join(envPrefix, "etc", "npmrc"):  "proxy=http://env-prefix.example\n",
			override:                                  "proxy=http://override.example\n",
		} {
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		baseEnv := []string{"ADAPTER_ROOT=" + userPrefix, "npm_config_userconfig=" + user}
		for _, tc := range []struct {
			name     string
			settings []string
			want     string
		}{
			{"Should use the user prefix", nil, "http://user-prefix.example"},
			{"Should prefer the environment prefix", []string{"NPM_CONFIG_PREFIX=" + envPrefix}, "http://env-prefix.example"},
			{
				"Should prefer the explicit global file",
				[]string{"NPM_CONFIG_PREFIX=" + envPrefix, "npm_config_globalconfig=" + override},
				"http://override.example",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				env := LaunchEnvironment(append(slices.Clone(baseEnv), tc.settings...), empty)
				if got, _ := subprocess.LookupEnv(env, "npm_config_proxy"); got != tc.want {
					t.Fatalf("proxy = %q, want %q", got, tc.want)
				}
				if len(tc.settings) == 0 {
					if _, ok := subprocess.LookupEnv(env, "npm_config_prefix"); ok {
						t.Error("the user prefix reached the adapter")
					}
				}
			})
		}
	})

	t.Run("Should honor the selected user global file before a derived path", func(t *testing.T) {
		t.Parallel()
		dir, projectDir := t.TempDir(), t.TempDir()
		user, override := filepath.Join(dir, "user"), filepath.Join(dir, "override")
		for file, value := range map[string]string{
			user:                                "globalconfig=${CONFIG_HOME}/global\n",
			filepath.Join(dir, "global"):        "proxy=http://user-global.example\n",
			override:                            "proxy=http://override.example\n",
			filepath.Join(projectDir, ".npmrc"): "globalconfig=${CONFIG_HOME}/override\n",
		} {
			if err := os.WriteFile(file, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		settings := []string{"npm_config_userconfig=" + user, "npm_config_prefix=" + dir, "CONFIG_HOME=" + dir}
		env := LaunchEnvironment(settings, projectDir)
		if got, _ := subprocess.LookupEnv(env, "npm_config_proxy"); got != "http://user-global.example" {
			t.Fatalf("proxy from the selected user global file = %q", got)
		}
		if _, ok := subprocess.LookupEnv(env, "npm_config_globalconfig"); ok {
			t.Error("the global file path reached the adapter")
		}
		settings = append(settings, "NPM_CONFIG_GLOBALCONFIG="+override)
		if got, _ := subprocess.LookupEnv(
			LaunchEnvironment(settings, projectDir),
			"npm_config_proxy",
		); got != "http://override.example" {
			t.Fatalf("proxy from the environment override = %q", got)
		}
	})

	t.Run("Should clear lower priority npm settings with null or an empty value", func(t *testing.T) {
		t.Parallel()
		global := filepath.Join(t.TempDir(), "global")
		user := filepath.Join(t.TempDir(), "user")
		projectDir := t.TempDir()
		for file, value := range map[string]string{
			global:                              "proxy=http://global.example\nhttps-proxy=http://secure.example\nnode-options=--no-warnings\n",
			user:                                "proxy=null\n",
			filepath.Join(projectDir, ".npmrc"): "node-options=\n",
		} {
			if err := os.WriteFile(file, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		overrides := []string{"npm_config_globalconfig=" + global, "npm_config_userconfig=" + user}
		env := LaunchEnvironment(overrides, projectDir)
		for _, name := range []string{"npm_config_proxy", "NODE_OPTIONS"} {
			if value, ok := subprocess.LookupEnv(env, name); ok {
				t.Errorf("%s = %q, want no export", name, value)
			}
		}
		if got, _ := subprocess.LookupEnv(env, "npm_config_https_proxy"); got != "http://secure.example" {
			t.Fatalf("unrelated global proxy = %q", got)
		}
		env = LaunchEnvironment(append(slices.Clone(overrides), "NODE_OPTIONS=--trace-warnings"), projectDir)
		if got, _ := subprocess.LookupEnv(env, "NODE_OPTIONS"); got != "--trace-warnings" {
			t.Fatalf("caller NODE_OPTIONS = %q", got)
		}
	})

	t.Run("Should keep a proxy setting of the caller", func(t *testing.T) {
		t.Parallel()
		env := LaunchEnvironment(append(slices.Clone(base), "npm_config_proxy=http://caller.example"), cwd)
		if got, _ := subprocess.LookupEnv(env, "npm_config_proxy"); got != "http://caller.example" {
			t.Fatalf("npm_config_proxy = %q, want the caller value", got)
		}
	})

	t.Run("Should ignore the letter case of a caller setting", func(t *testing.T) {
		t.Parallel()
		env := LaunchEnvironment(append(slices.Clone(base), "NPM_CONFIG_HTTPS_PROXY=http://caller.example"), cwd)
		if got, ok := subprocess.LookupEnv(env, "npm_config_https_proxy"); ok && got != "http://caller.example" {
			t.Fatalf("npm_config_https_proxy = %q, want only the caller value", got)
		}
	})

	t.Run("Should export the Node options that npx exports", func(t *testing.T) {
		t.Parallel()
		empty, custom := t.TempDir(), filepath.Join(t.TempDir(), "custom-npmrc")
		file := "node-options = --max-old-space-size=8192 --use-system-ca ; for the proxy\n"
		if err := os.WriteFile(custom, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		quoted := filepath.Join(t.TempDir(), "quoted-npmrc")
		if err := os.WriteFile(quoted, []byte("node-options=\"--title=a#b\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		const fromFile = "--max-old-space-size=8192 --use-system-ca"
		for _, tc := range []struct {
			name string
			env  []string
			want string
		}{
			{"Should read the user file", []string{"npm_config_userconfig=" + custom}, fromFile},
			{"Should read the user file of an uppercase name", []string{"NPM_CONFIG_USERCONFIG=" + custom}, fromFile},
			{"Should keep a comment sign in quotes", []string{"npm_config_userconfig=" + quoted}, "--title=a#b"},
			{
				"Should replace NODE_OPTIONS of the caller",
				[]string{"npm_config_userconfig=" + custom, "NODE_OPTIONS=--no-warnings"},
				fromFile,
			},
			{
				"Should prefer the environment setting of npm",
				[]string{"npm_config_userconfig=" + custom, "NPM_CONFIG_NODE_OPTIONS=--trace-warnings"},
				"--trace-warnings",
			},
			{"Should keep NODE_OPTIONS without an npm setting", []string{"NODE_OPTIONS=--no-warnings"}, "--no-warnings"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				env := LaunchEnvironment(append([]string{"PATH=/bin", "HOME=" + empty}, tc.env...), empty)
				if got, _ := subprocess.LookupEnv(env, "NODE_OPTIONS"); got != tc.want {
					t.Fatalf("NODE_OPTIONS = %q, want %q", got, tc.want)
				}
			})
		}
	})
}

func TestNodeVersion(t *testing.T) {
	t.Parallel()

	t.Run("Should share a cold Node probe across fifty starts in one directory", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			cache := newNodeVersionCache()
			var calls atomic.Int32
			release := make(chan struct{})
			read := func() string {
				calls.Add(1)
				<-release
				return "24.0.0"
			}
			key := nodeKey{path: "/bin/node", dir: "/project"}
			results := make(chan string, 50)
			for range cap(results) {
				go func() { results <- cache.get(t.Context(), key, read) }()
			}
			synctest.Wait()
			close(release)
			for range cap(results) {
				if got := <-results; got != "24.0.0" {
					t.Fatalf("get() = %q, want 24.0.0", got)
				}
			}
			if got := cache.get(t.Context(), key, read); got != "24.0.0" || calls.Load() != 1 {
				t.Fatalf("cached version = %q after %d probes, want 24.0.0 after one probe", got, calls.Load())
			}
			key.dir = "/other"
			if got := cache.get(t.Context(), key, func() string { return "22.0.0" }); got != "22.0.0" {
				t.Fatalf("version in another directory = %q, want 22.0.0", got)
			}
		})
	})

	t.Run("Should cancel a waiter and allow a new owner after the first owner exits", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			cache := newNodeVersionCache()
			key := nodeKey{path: "/bin/node", dir: "/project"}
			first, stopFirst := context.WithCancel(t.Context())
			defer stopFirst()
			waiter, stopWaiter := context.WithCancel(t.Context())
			defer stopWaiter()
			owner := make(chan string, 1)
			go func() {
				owner <- cache.get(first, key, func() string {
					<-first.Done()
					return ""
				})
			}()
			synctest.Wait()
			abandoned := make(chan string, 1)
			active := make(chan string, 1)
			go func() { abandoned <- cache.get(waiter, key, func() string { return "unexpected" }) }()
			go func() { active <- cache.get(t.Context(), key, func() string { return "24.0.0" }) }()
			synctest.Wait()
			stopWaiter()
			if got := <-abandoned; got != "" {
				t.Fatalf("canceled waiter got %q, want no version", got)
			}
			stopFirst()
			if got := <-owner; got != "" {
				t.Fatalf("canceled owner got %q, want no version", got)
			}
			if got := <-active; got != "24.0.0" {
				t.Fatalf("active waiter got %q, want 24.0.0", got)
			}
		})
	})
}
