package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func requiredLoopFlag(field string, value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", cliErrorf("cli: --%s is required", field)
	}
	return trimmed, nil
}

func readLoopDefinitionFile(ctx context.Context, path string) (dsl.Definition, error) {
	if ctx == nil {
		return dsl.Definition{}, cliErrorf("cli: loop definition context is required")
	}
	if err := ctx.Err(); err != nil {
		return dsl.Definition{}, wrapCLIError("cli: read loop definition", err)
	}
	body, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return dsl.Definition{}, wrapCLIError("cli: read loop definition file", err)
	}
	definition, err := dsl.Parse(body)
	if err != nil {
		return dsl.Definition{}, wrapCLIError("cli: parse loop definition file", err)
	}
	if err := looppkg.ValidateDefinitionRuntime(ctx, nil, definition); err != nil {
		return dsl.Definition{}, wrapCLIError("cli: validate loop definition runtime", err)
	}
	return definition, nil
}

func loopDefinitionDocumentFromDefinition(definition dsl.Definition) (contract.LoopDefinitionDocument, error) {
	document, err := contract.NewLoopDefinitionDocument(definition)
	if err != nil {
		return contract.LoopDefinitionDocument{}, wrapCLIError("cli: convert loop definition", err)
	}
	return document, nil
}

func readLoopConfigFile(path string) (looppkg.LoopConfig, error) {
	body, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return looppkg.LoopConfig{}, wrapCLIError("cli: read loop config file", err)
	}
	// Web/Docs Impact: YAML is CLI-local; Web uses typed HTTP JSON and site docs cover the unchanged public fields.
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	var document any
	if err := decoder.Decode(&document); err != nil {
		return looppkg.LoopConfig{}, wrapCLIError("cli: parse loop config file", err)
	}
	if err := decoder.Decode(&struct{}{}); err == nil {
		return looppkg.LoopConfig{}, cliErrorf("cli: parse loop config file: expected one document")
	} else if !errors.Is(err, io.EOF) {
		return looppkg.LoopConfig{}, wrapCLIError("cli: parse loop config file: expected one document", err)
	}
	encoded, err := json.Marshal(document)
	if err != nil {
		return looppkg.LoopConfig{}, wrapCLIError("cli: encode loop config file as JSON", err)
	}
	var cfg looppkg.LoopConfig
	jsonDecoder := json.NewDecoder(bytes.NewReader(encoded))
	jsonDecoder.DisallowUnknownFields()
	if err := jsonDecoder.Decode(&cfg); err != nil {
		return looppkg.LoopConfig{}, wrapCLIError("cli: parse loop config file", err)
	}
	return cfg, nil
}

func loopConfigPayloadFromDomain(ctx context.Context, cfg *looppkg.LoopConfig) (*contract.LoopConfig, error) {
	if ctx == nil {
		return nil, cliErrorf("cli: loop config context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, wrapCLIError("cli: validate loop config", err)
	}
	if cfg == nil {
		return nil, nil
	}
	if err := looppkg.ValidateLoopConfigRuntime(ctx, nil, *cfg); err != nil {
		return nil, wrapCLIError("cli: validate loop config runtime", err)
	}
	body, err := json.Marshal(cfg)
	if err != nil {
		return nil, wrapCLIError("cli: marshal loop config", err)
	}
	var payload contract.LoopConfig
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, wrapCLIError("cli: unmarshal loop config payload", err)
	}
	return &payload, nil
}

// parseLoopInputFlagText keeps --input text exactly as the operator typed it.
// Loop runs and forks coerce it only once the declared input types are known.
func parseLoopInputFlagText(flags []string) (map[string]string, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	values := make(map[string]string, len(flags))
	for _, flag := range flags {
		key, value, err := splitLoopKeyValue(flag)
		if err != nil {
			return nil, err
		}
		if _, exists := values[key]; exists {
			return nil, cliErrorf("cli: duplicate --input key %q", key)
		}
		values[key] = value
	}
	return values, nil
}

func parseLoopConfigSetFlags(flags []string) (*looppkg.LoopConfig, error) {
	if len(flags) == 0 {
		return nil, nil
	}
	values := make(map[string]any, len(flags))
	for _, flag := range flags {
		key, value, err := splitLoopKeyValue(flag)
		if err != nil {
			return nil, err
		}
		if _, exists := values[key]; exists {
			return nil, cliErrorf("cli: duplicate --set key %q", key)
		}
		values[key] = parseLoopValue(value)
	}
	body, err := json.Marshal(values)
	if err != nil {
		return nil, wrapCLIError("cli: marshal loop config flags", err)
	}
	var cfg looppkg.LoopConfig
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return nil, wrapCLIError("cli: parse loop config flags", err)
	}
	return &cfg, nil
}

func splitLoopKeyValue(raw string) (string, string, error) {
	key, value, ok := strings.Cut(raw, "=")
	key = strings.TrimSpace(key)
	if !ok || key == "" {
		return "", "", cliErrorf("cli: expected key=value, got %q", raw)
	}
	return key, strings.TrimSpace(value), nil
}

func parseLoopValue(raw string) any {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err == nil {
		if err := decoder.Decode(&struct{}{}); errors.Is(err, io.EOF) {
			return value
		}
	}
	return raw
}

func loopConfigFromFlags(filePath string, setFlags []string) (looppkg.LoopConfig, error) {
	var cfg looppkg.LoopConfig
	hasFile := strings.TrimSpace(filePath) != ""
	hasSet := len(setFlags) > 0
	switch {
	case !hasFile && !hasSet:
		return looppkg.LoopConfig{}, cliErrorf("cli: --file or --set is required")
	case hasFile && hasSet:
		return looppkg.LoopConfig{}, cliErrorf("cli: --file and --set cannot be combined")
	case hasFile:
		return readLoopConfigFile(filePath)
	default:
		parsed, err := parseLoopConfigSetFlags(setFlags)
		if err != nil {
			return looppkg.LoopConfig{}, err
		}
		if parsed != nil {
			cfg = *parsed
		}
		return cfg, nil
	}
}

func parseLoopGateDecision(raw string) (looppkg.GateDecision, error) {
	decision := looppkg.GateDecision(strings.TrimSpace(raw))
	switch decision {
	case looppkg.GateDecisionApprove, looppkg.GateDecisionRequestChanges, looppkg.GateDecisionReject:
		return decision, nil
	default:
		return "", cliErrorf("cli: --decision must be approve, request_changes, or reject")
	}
}

func executeLoopRunAction(
	ctx context.Context,
	client loopCommandClient,
	verb string,
	workspaceID string,
	runID string,
	credentials agentidentity.Credentials,
) (contract.LoopMutationResponse, error) {
	switch strings.TrimSpace(verb) {
	case loopCancelKey:
		return client.CancelLoopRun(ctx, workspaceID, runID, credentials)
	case loopPauseKey:
		if err := client.PauseLoopRun(ctx, workspaceID, runID, credentials); err != nil {
			return contract.LoopMutationResponse{}, err
		}
	case loopResumeKey:
		if err := client.ResumeLoopRun(ctx, workspaceID, runID, credentials); err != nil {
			return contract.LoopMutationResponse{}, err
		}
	default:
		return contract.LoopMutationResponse{}, cliErrorf("cli: unsupported loop run action %q", verb)
	}
	return contract.LoopMutationResponse{OK: true, RunID: runID}, nil
}

func writeLoopDefinition(cmd *cobra.Command, response *contract.LoopResponse) error {
	if response == nil {
		return cliErrorf("cli: loop response is required")
	}
	return writeCommandOutput(
		cmd,
		loopOutputBundle(*response, fmt.Sprintf("Loop %s v%d", response.Loop.Name, response.Loop.Version)),
	)
}

func editLoopDefinition(
	cmd *cobra.Command,
	deps commandDeps,
	client loopCommandClient,
	workspaceID string,
	name string,
	editorOverride string,
) (response contract.LoopResponse, err error) {
	current, err := client.GetLoop(cmd.Context(), workspaceID, name)
	if err != nil {
		return contract.LoopResponse{}, err
	}
	body, err := yaml.Marshal(current.Loop.Definition)
	if err != nil {
		return contract.LoopResponse{}, wrapCLIError("cli: marshal loop definition", err)
	}
	tempFile, err := os.CreateTemp("", "compozy-loop-*.yaml")
	if err != nil {
		return contract.LoopResponse{}, wrapCLIError("cli: create temp loop definition", err)
	}
	tempPath := tempFile.Name()
	defer func() {
		if removeErr := deps.removeFile(tempPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, wrapCLIError("cli: remove temp loop definition", removeErr))
		}
	}()
	if _, err := tempFile.Write(body); err != nil {
		closeErr := tempFile.Close()
		if closeErr != nil {
			return contract.LoopResponse{}, errors.Join(
				wrapCLIError("cli: write temp loop definition", err),
				wrapCLIError("cli: close temp loop definition", closeErr),
			)
		}
		return contract.LoopResponse{}, wrapCLIError("cli: write temp loop definition", err)
	}
	if err := tempFile.Close(); err != nil {
		return contract.LoopResponse{}, wrapCLIError("cli: close temp loop definition", err)
	}
	editor, err := loopEditorCommand(deps, editorOverride)
	if err != nil {
		return contract.LoopResponse{}, err
	}
	editorCmd := exec.CommandContext(cmd.Context(), editor, tempPath)
	editorCmd.Stdin = os.Stdin
	editorCmd.Stdout = cmd.OutOrStdout()
	editorCmd.Stderr = cmd.ErrOrStderr()
	if err := editorCmd.Run(); err != nil {
		return contract.LoopResponse{}, wrapCLIError("cli: run editor", err)
	}
	next, err := readLoopDefinitionFile(cmd.Context(), tempPath)
	if err != nil {
		return contract.LoopResponse{}, err
	}
	document, err := loopDefinitionDocumentFromDefinition(next)
	if err != nil {
		return contract.LoopResponse{}, err
	}
	expected := current.Loop.Version
	return client.PatchLoop(cmd.Context(), workspaceID, name, contract.PatchLoopRequest{
		ExpectedVersion: &expected,
		Definition:      document,
	}, agentCredentialsFromEnv(deps))
}

func loopEditorCommand(deps commandDeps, override string) (string, error) {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return trimmed, nil
	}
	if deps.getenv == nil {
		return "", cliErrorf("cli: EDITOR is required")
	}
	editor := strings.TrimSpace(deps.getenv("EDITOR"))
	if editor == "" {
		return "", cliErrorf("cli: EDITOR is required")
	}
	if deps.lookPath == nil {
		return editor, nil
	}
	resolved, err := deps.lookPath(editor)
	if err != nil {
		return "", wrapCLIError("cli: resolve editor %q", err, editor)
	}
	if strings.TrimSpace(resolved) == "" {
		return editor, nil
	}
	return resolved, nil
}

func loopOutputBundle(value any, summary string) outputBundle {
	return outputBundle{
		jsonValue: value,
		human: func() (string, error) {
			return strings.TrimSpace(summary), nil
		},
		toon: func() (string, error) {
			body, err := json.Marshal(value)
			if err != nil {
				return "", fmt.Errorf("cli: marshal loop toon payload: %w", err)
			}
			return renderToonObject(loopLoopKey, []string{loopPayloadKey}, []string{string(body)}), nil
		},
	}
}

func loopRunOutputBundle(response contract.RunLoopResponse, summary string) outputBundle {
	bundle := loopOutputBundle(response, summary)
	bundle.human = func() (string, error) {
		lines := []string{strings.TrimSpace(summary)}
		if response.DryRun != nil {
			keys := slices.Sorted(maps.Keys(response.DryRun.ResolvedInputs))
			for _, key := range keys {
				encoded, err := json.Marshal(response.DryRun.ResolvedInputs[key])
				if err != nil {
					return "", wrapCLIError("cli: render effective Loop input %q", err, key)
				}
				lines = append(lines, fmt.Sprintf(
					humanLabel("Input %s=%s (origin: %s)"),
					key,
					encoded,
					OutputHuman.domainLabel(loopInputDomain, string(response.DryRun.InputOrigins[key])),
				))
			}
			lines = append(lines, fmt.Sprintf(
				humanLabel("Effective iteration cap=%s (source: %s)"),
				OutputHuman.count(response.DryRun.EffectiveConfig.IterationCap),
				OutputHuman.domainLabel("loop_source.", response.DryRun.EffectiveConfig.Sources["/iteration_cap"]),
			))
		}
		if strings.TrimSpace(response.WebURL) != "" {
			lines = append(lines, strings.TrimSpace(response.WebURL))
		}
		return strings.Join(lines, "\n"), nil
	}
	return bundle
}

func writeLoopMutationOK(cmd *cobra.Command, verb string, id string) error {
	return writeCommandOutput(cmd, loopOutputBundle(
		map[string]any{"ok": true},
		fmt.Sprintf(
			"Loop %s %s",
			strings.TrimSpace(id),
			OutputHuman.domainLabel("loop_action.", strings.TrimSpace(verb)),
		),
	))
}
