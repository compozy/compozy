package acpadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/compozy/compozy/internal/subprocess"
)

const (
	npmStopTimeout    = 5 * time.Second
	npmCleanupTimeout = 10 * time.Second
	npmDrainTimeout   = time.Second
	npmOutputLimit    = 8 << 20
)

// npm also reports ETARGET for missing packages. Only its date restriction
// permits an older candidate without treating the attempt as a failure.
func isReleaseAgeRefusal(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	message := strings.ToLower(err.Error())
	return (strings.Contains(message, "etarget") || strings.Contains(message, "notarget")) &&
		(strings.Contains(message, "with a date before") || strings.Contains(message, "min-release-age"))
}

// npmClient is the network boundary of the package.
type npmClient interface {
	// install fills node_modules of dir. A locked install follows the lockfile exactly.
	install(ctx context.Context, dir string, req installRequest) error
	releases(ctx context.Context, pkg string) (registryAnswer, error)
	deprecated(ctx context.Context, pkg, version string) (bool, error)
}

type installRequest struct {
	locked       bool
	omitOptional bool
	niceness     int
}

// privateInstall keeps an install in its directory and makes npm write a lockfile
// with a package list. An .npmrc file can change each of these settings. Settings
// that limit the versions, such as min-release-age, stay with the user.
var privateInstall = []string{
	"--global=false", "--location=project", "--dry-run=false", "--save=true",
	"--package-lock=true", "--package-lock-only=false", "--lockfile-version=3",
}

type npmCLI struct {
	environment func() []string
	niceness    int
	logger      *slog.Logger
}

func (n npmCLI) install(ctx context.Context, dir string, req installRequest) error {
	// The cached document of the package can be older than the requested version.
	// A lockfile names each file by its hash, so only a locked install trusts the cache.
	args := []string{"install", "--prefer-online"}
	if req.locked {
		args = []string{"ci", "--prefer-offline"}
	}
	args = append(args, privateInstall...)
	args = append(args, "--no-audit", "--no-fund", "--loglevel=error")
	if req.omitOptional {
		args = append(args, "--omit=optional")
	}
	_, err := n.run(ctx, dir, req.niceness, args...)
	return err
}

func (n npmCLI) releases(ctx context.Context, pkg string) (registryAnswer, error) {
	data, err := n.view(ctx, pkg, "versions", "time", "dist-tags")
	if err != nil {
		return registryAnswer{}, err
	}
	var document struct {
		Versions stringList        `json:"versions"`
		Time     map[string]string `json:"time"`
		Tags     map[string]string `json:"dist-tags"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return registryAnswer{}, fmt.Errorf("acpadapter: decode npm releases: %w", err)
	}
	found := registryAnswer{latest: document.Tags["latest"]}
	if _, err := semver.StrictNewVersion(found.latest); err != nil {
		return registryAnswer{}, fmt.Errorf("acpadapter: npm returned no usable latest version: %w", err)
	}
	for _, version := range document.Versions {
		published, err := time.Parse(time.RFC3339, document.Time[version])
		if err != nil {
			continue
		}
		found.releases = append(found.releases, release{version: version, publishedAt: published})
	}
	return found, nil
}

func (n npmCLI) deprecated(ctx context.Context, pkg, version string) (bool, error) {
	data, err := n.view(ctx, pkg+"@"+version, "version", "deprecated")
	if err != nil {
		return false, err
	}
	// npm prints a bare string when only one of the fields has a value.
	var only string
	if json.Unmarshal(data, &only) == nil {
		if only != version {
			return false, errors.New("acpadapter: npm did not return the requested version")
		}
		return false, nil
	}
	var document struct {
		Version    string          `json:"version"`
		Deprecated json.RawMessage `json:"deprecated"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return false, fmt.Errorf("acpadapter: decode npm release: %w", err)
	}
	if document.Version != version {
		return false, errors.New("acpadapter: npm did not return the requested version")
	}
	note := string(document.Deprecated)
	return note != "" && note != `""` && note != "null" && note != "false", nil
}

func (n npmCLI) view(ctx context.Context, spec string, fields ...string) (data []byte, err error) {
	// A neutral directory keeps the .npmrc of a project out of the registry selection.
	dir, err := os.MkdirTemp("", "compozy-acp-view-")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	if err := os.WriteFile(filepath.Join(dir, manifestFile), []byte(`{"private":true}`), 0o600); err != nil {
		return nil, err
	}
	args := append([]string{"view", spec}, fields...)
	return n.run(ctx, dir, n.niceness, append(args, "--json", "--loglevel=error")...)
}

func (n npmCLI) run(ctx context.Context, dir string, niceness int, args ...string) (out []byte, resultErr error) {
	env := localNPMEnvironment(n.environment())
	executable, err := subprocess.ResolveExecutable("npm", env, dir)
	if err != nil {
		return nil, fmt.Errorf("acpadapter: resolve npm: %w", err)
	}
	process, err := subprocess.Launch(ctx, subprocess.LaunchConfig{
		Command: executable, Executable: executable, Args: args, Dir: dir, Env: env, Logger: n.logger,
		DisableTransport: true, ShutdownTimeout: npmStopTimeout, Niceness: niceness,
	})
	if err != nil {
		return nil, fmt.Errorf("acpadapter: start npm %s: %w", args[0], err)
	}
	var output bytes.Buffer
	read := make(chan error, 1)
	go func() {
		_, err := io.Copy(&output, io.LimitReader(process.Stdout(), npmOutputLimit+1))
		_, drainErr := io.Copy(io.Discard, process.Stdout())
		read <- errors.Join(err, drainErr)
	}()
	select {
	case <-process.Done():
		err = process.Wait()
	case <-ctx.Done():
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), npmCleanupTimeout)
		defer cancel()
		err = errors.Join(ctx.Err(), process.Shutdown(stopCtx))
	}
	readErr := drainNPMOutput(process.Stdout(), read)
	if closeErr := process.Stdout().Close(); closeErr != nil && !errors.Is(closeErr, os.ErrClosed) {
		readErr = errors.Join(readErr, closeErr)
	}
	if err != nil {
		return nil, fmt.Errorf("acpadapter: npm %s: %w", args[0], err)
	}
	if readErr != nil && !errors.Is(readErr, os.ErrClosed) {
		return nil, fmt.Errorf("acpadapter: read npm %s output: %w", args[0], readErr)
	}
	if output.Len() > npmOutputLimit {
		return nil, fmt.Errorf("acpadapter: npm %s output is too large", args[0])
	}
	return output.Bytes(), nil
}

// drainNPMOutput waits for the reader after npm ended. An install script can leave a detached child that
// keeps the output open, so the wait has a limit.
func drainNPMOutput(stdout io.Closer, read <-chan error) error {
	timer := time.NewTimer(npmDrainTimeout)
	defer timer.Stop()
	select {
	case err := <-read:
		return err
	case <-timer.C:
		return errors.Join(stdout.Close(), <-read)
	}
}

// localNPMEnvironment removes the settings that move an install out of its
// directory. The registry, proxy, certificate, and cache settings stay.
func localNPMEnvironment(env []string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ReplaceAll(strings.ToLower(name), "-", "_") {
		case "init_cwd", "npm_config_global", "npm_config_location", "npm_config_prefix", "npm_config_local_prefix",
			"npm_config_workspace", "npm_config_workspaces", "npm_config_package_lock", "npm_config_package_lock_only",
			"npm_config_dry_run", "npm_config_omit", "npm_config_include":
			return true
		}
		return false
	})
}

// stringList accepts the bare string that npm prints for a list with one item.
type stringList []string

func (l *stringList) UnmarshalJSON(data []byte) error {
	var one string
	if json.Unmarshal(data, &one) == nil {
		*l = stringList{one}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(l))
}
