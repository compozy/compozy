package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerexec"
)

// isAutomaticOpenCodeDiscovery reports whether the automatic OpenCode discovery path owns the source.
func isAutomaticOpenCodeDiscovery(providerID string, provider compozyconfig.ProviderConfig) bool {
	if compozyconfig.CanonicalProviderName(providerID) != liveSourcesOpencodeKey {
		return false
	}
	return strings.TrimSpace(provider.Models.Discovery.Command) == ""
}

// parseOpenCodeMajorVersion detects exactly one semantic version from `--version` output.
func parseOpenCodeMajorVersion(output string) (uint64, error) {
	trimmed := strings.TrimSpace(output)
	if rest, ok := strings.CutPrefix(trimmed, "opencode "); ok {
		trimmed = strings.TrimSpace(rest)
	}
	version, err := semver.StrictNewVersion(strings.TrimPrefix(strings.TrimSpace(trimmed), "v"))
	if err != nil {
		return 0, fmt.Errorf("model catalog: could not determine OpenCode version")
	}
	major := version.Major()
	if major != 1 && major != 2 {
		return 0, fmt.Errorf(
			"model catalog: unsupported OpenCode major version %d; supported versions are 1 and 2",
			major,
		)
	}
	return major, nil
}

func (s *LiveProviderSource) listOpenCode(
	ctx context.Context,
	provider compozyconfig.ProviderConfig,
	env []string,
	expectedFingerprint string,
	timeout time.Duration,
	now time.Time,
) ([]ModelRow, error) {
	if ctx == nil {
		return nil, fmt.Errorf("model catalog: live provider context is required")
	}
	resolved, err := providerexec.ResolveOpenCodeCommand(provider, env, s.workingDir)
	if err != nil {
		return nil, err
	}
	base, err := providerexec.DeriveOpenCodeDiscoveryBase(resolved)
	if err != nil {
		return nil, err
	}
	// Discovery must run under the same private assignments the session launch applies.
	runEnv := providerexec.ApplyOpenCodeAssignments(env, base.Environment)
	if want := strings.TrimSpace(expectedFingerprint); want != "" {
		current := s.executionFingerprintForProvider(provider, s.activeProviderRouteIdentityFor(provider))
		if current != want {
			return nil, fmt.Errorf("model catalog: OpenCode discovery invocation changed during refresh")
		}
	}
	versionOutput, err := s.runOpenCodeVersion(ctx, base.Executable, base.Args, runEnv, timeout)
	if err != nil {
		return nil, err
	}
	major, err := parseOpenCodeMajorVersion(versionOutput)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if major == 2 {
		if s.openCodeV2Probe == nil {
			return nil, errors.New("model catalog: OpenCode v2 model probe is required")
		}
		payload, err := s.openCodeV2Probe.FetchModels(ctx, OpenCodeV2ProbeRequest{
			ProviderID: s.providerID,
			Executable: base.Executable,
			Args:       slices.Clone(base.Args),
			Cwd:        strings.TrimSpace(s.workingDir),
			Env:        slices.Clone(runEnv),
			Timeout:    timeout,
		})
		if err != nil {
			return nil, err
		}
		return parseOpenCodeV2ModelRows(s.providerID, payload, now)
	}
	listArgs := append(append([]string(nil), base.Args...), "models", "--verbose")
	listOutput, err := s.runOpenCodeList(ctx, base.Executable, listArgs, runEnv, timeout)
	if err != nil {
		return nil, err
	}
	return parseOpenCodeV1ModelRows(s.providerID, listOutput, now)
}

func (s *LiveProviderSource) openCodeDiscoveryRequest(
	command string,
	args []string,
	env []string,
	timeout time.Duration,
) DiscoveryCommandRequest {
	return DiscoveryCommandRequest{
		ProviderID: s.providerID,
		Command:    command,
		Args:       args,
		Dir:        s.workingDir,
		Env:        env,
		Timeout:    timeout,
	}
}

// runOpenCodeVersion runs `--version` without echoing its stdout on failure.
func (s *LiveProviderSource) runOpenCodeVersion(
	ctx context.Context,
	command string,
	prefix []string,
	env []string,
	timeout time.Duration,
) (string, error) {
	args := append(append([]string(nil), prefix...), "--version")
	result, err := s.commandExecutor.RunDiscoveryCommand(
		ctx,
		s.openCodeDiscoveryRequest(command, args, env, timeout),
	)
	if err != nil {
		if detail := RedactString(firstNonEmptyLine(result.Stderr)); detail != "" {
			return "", fmt.Errorf("model catalog: could not determine OpenCode version: %s: %w", detail, err)
		}
		return "", fmt.Errorf("model catalog: could not determine OpenCode version: %w", err)
	}
	if result.ExitCode != 0 {
		detail := RedactString(firstNonEmptyLine(result.Stderr))
		if detail == "" {
			detail = noDiscoveryDiagnostic
		}
		return "", fmt.Errorf("model catalog: could not determine OpenCode version: %s", detail)
	}
	return result.Stdout, nil
}

// runOpenCodeList runs the OpenCode v1 `models --verbose` catalog command with shared redaction.
func (s *LiveProviderSource) runOpenCodeList(
	ctx context.Context,
	command string,
	args []string,
	env []string,
	timeout time.Duration,
) (string, error) {
	result, err := s.commandExecutor.RunDiscoveryCommand(
		ctx,
		s.openCodeDiscoveryRequest(command, args, env, timeout),
	)
	if failure := discoveryFailure(s.providerID, result, err); failure != nil {
		return "", failure
	}
	return result.Stdout, nil
}
