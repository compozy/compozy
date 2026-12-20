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
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/spf13/cobra"
)

type extensionInputFlags struct {
	values []string
	file   string
	digest string
}

func (f *extensionInputFlags) register(cmd *cobra.Command) {
	f.registerValues(cmd)
	cmd.Flags().StringVar(&f.digest, "expected-digest", "", "Pin the SHA-256 digest of the reviewed extension")
}

func (f *extensionInputFlags) registerValues(cmd *cobra.Command) {
	cmd.Flags().StringArrayVar(&f.values, "input", nil, "Set a manifest input as id=value (repeatable)")
	cmd.Flags().
		StringVar(&f.file, "input-file", "", "Read input values from a JSON object of {value} or {vault_ref} envelopes")
}

// promptExtensionInstallInputs answers an extension_inputs_required refusal on an interactive terminal. It
// prompts for the listed inputs in input_definitions order and returns the plan to retry with the merged
// values. An unpinned retry pins the refused package's digest, so the prompted values reach only the
// bytes the refusal described. It reports false when the refusal is not prompted, so the caller keeps
// the original error.
func promptExtensionInstallInputs(
	cmd *cobra.Command, deps commandDeps, prompter *extensionInputPrompter, plan extensionInstallPlan, installErr error,
) (extensionInstallPlan, bool, error) {
	apiErr, ok := errors.AsType[*extensionOperationAPIError](installErr)
	// A dependency's own inputs refusal names the dependency; its inputs are set up separately.
	if !ok || apiErr.payload.Code != diagnosticcontract.CodeExtensionInputsRequired || apiErr.payload.Dependency != "" {
		return plan, false, nil
	}
	interactive, err := extensionInputsInteractive(cmd, deps)
	if err != nil || !interactive {
		return plan, false, err
	}
	listed := append(slices.Clone(apiErr.payload.Inputs), apiErr.payload.Invalid...)
	inputs := make([]extensionPromptInput, 0, len(listed))
	for _, definition := range apiErr.payload.InputDefinitions {
		if slices.Contains(listed, definition.ID) {
			inputs = append(inputs, extensionPromptInput{
				ID: definition.ID, Prompt: definition.Prompt, Type: definition.Type,
				Required: definition.Required, Default: definition.Default,
			})
		}
	}
	if len(inputs) == 0 {
		return plan, false, nil
	}
	values, err := prompter.promptAll(cmd.Context(), inputs)
	if err != nil {
		return plan, false, err
	}
	retry := extensionInstallPlan{Attempts: slices.Clone(plan.Attempts)}
	for index := range retry.Attempts {
		merged := maps.Clone(retry.Attempts[index].Inputs)
		if merged == nil {
			merged = make(map[string]extensioninput.Value, len(values))
		}
		maps.Copy(merged, values)
		retry.Attempts[index].Inputs = merged
		if retry.Attempts[index].ExpectedDigest == "" {
			retry.Attempts[index].ExpectedDigest = apiErr.payload.FetchedDigest
		}
	}
	return retry, true, nil
}

func prepareExtensionCLIInputs(
	ctx context.Context, deps commandDeps, plan extensionInstallPlan, flags extensionInputFlags,
) (extensionInstallPlan, *ExtensionInstallPreviewRecord, error) {
	if err := extensionpkg.ValidateExpectedDigest(flags.digest); err != nil {
		return extensionInstallPlan{}, nil, err
	}
	values, err := readExtensionInputFile(flags.file)
	if err != nil {
		return extensionInstallPlan{}, nil, err
	}
	var selectedPreview *ExtensionInstallPreviewRecord
	selected, err := runExtensionInstallAttempts(
		plan.Attempts,
		func(request InstallExtensionRequest) (InstallExtensionRequest, error) {
			if strings.TrimSpace(flags.digest) != "" {
				request.ExpectedDigest = strings.ToLower(strings.TrimSpace(flags.digest))
			}
			preview, types, err := extensionCLIInputMetadata(ctx, deps, request, len(flags.values) > 0)
			if err != nil {
				return InstallExtensionRequest{}, err
			}
			if preview != nil && request.ExpectedDigest == "" {
				request.ExpectedDigest = preview.DigestSHA256
			}
			catalogInstall := request.Source == contract.InstallExtensionSourceCurated ||
				request.Source == contract.InstallExtensionSourceMarketplace
			if catalogInstall && request.ExpectedDigest == "" {
				return InstallExtensionRequest{}, cliErrorf("cli: current extension listing has no acquisition digest")
			}
			request.Inputs, err = mergeExtensionInputFlags(values, flags.values, types)
			if err != nil {
				return InstallExtensionRequest{}, err
			}
			selectedPreview = preview
			return request, nil
		},
	)
	if err != nil {
		return extensionInstallPlan{}, nil, err
	}
	return extensionInstallPlan{Attempts: []InstallExtensionRequest{selected}}, selectedPreview, nil
}

func extensionCLIInputMetadata(
	ctx context.Context, deps commandDeps, request InstallExtensionRequest, needsTypes bool,
) (*ExtensionInstallPreviewRecord, map[string]string, error) {
	if request.Source == contract.InstallExtensionSourceLocalPath {
		prepared, err := prepareExtensionInstall(request.Ref)
		if err != nil {
			return nil, nil, err
		}
		if err := extensionpkg.CheckExpectedDigest(request.ExpectedDigest, prepared.Checksum); err != nil {
			return nil, nil, err
		}
		types := make(map[string]string, len(prepared.Manifest.Inputs))
		for _, input := range prepared.Manifest.Inputs {
			types[input.ID] = input.Type
		}
		return &ExtensionInstallPreviewRecord{Name: prepared.Manifest.Name, DigestSHA256: prepared.Checksum}, types, nil
	}
	if request.Source != contract.InstallExtensionSourceCurated &&
		request.Source != contract.InstallExtensionSourceMarketplace &&
		!needsTypes {
		return nil, nil, nil
	}
	client, err := requireExtensionDaemonClient(ctx, deps)
	if err != nil {
		return nil, nil, err
	}
	preview, err := client.PreviewExtensionInstall(ctx, request)
	if err != nil {
		return nil, nil, err
	}
	types := make(map[string]string, len(preview.Inputs))
	for _, input := range preview.Inputs {
		types[input.ID] = input.Type
	}
	return &preview, types, nil
}

func renderExtensionInputExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	input, ok := errors.AsType[*extensionpkg.InputValidationError](err)
	if !ok || input == nil || input.Error() != err.Error() {
		return "", false
	}
	reason := input.Reason
	if text, found := portugueseOutput()["extension_input."+reason]; found {
		reason = text
	}
	message := fmt.Sprintf(humanLabel("extension: input %q: %s"), input.InputID, reason)
	return humanLabel(humanErrorPrefix) + message, true
}

func mergeExtensionInputFlags(
	values map[string]extensioninput.Value, flags []string, types map[string]string,
) (map[string]extensioninput.Value, error) {
	for _, flag := range flags {
		id, value, found := strings.Cut(flag, "=")
		id = strings.TrimSpace(id)
		if !found || id == "" {
			return nil, cliErrorf("cli: --input requires id=value")
		}
		inputType, known := types[id]
		if !known {
			return nil, &extensionpkg.InputValidationError{InputID: id, Reason: "unknown input id"}
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, cliErrorf("cli: encode input %q", id)
		}
		if inputType == "boolean" {
			raw = json.RawMessage(value)
		}
		normalized, err := extensionpkg.NormalizeInputJSON(inputType, raw)
		if err != nil {
			return nil, &extensionpkg.InputValidationError{
				InputID: id,
				Reason:  "invalid value for the declared type (maximum 8 KB)",
			}
		}
		if values == nil {
			values = make(map[string]extensioninput.Value)
		}
		values[id] = extensioninput.Value{Value: normalized}
	}
	return values, nil
}

func readExtensionInputFile(path string) (map[string]extensioninput.Value, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, wrapCLIError("cli: open input file", err)
	}
	defer file.Close()
	const maxInputFileBytes = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxInputFileBytes+1))
	if err != nil || len(data) > maxInputFileBytes {
		return nil, cliErrorf("cli: input file could not be read within the 1 MB limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var values map[string]extensioninput.Value
	if decoder.Decode(&values) != nil || values == nil {
		return nil, cliErrorf("cli: input file must be a JSON object of {value} or {vault_ref} envelopes")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, cliErrorf("cli: input file must contain exactly one JSON object")
	}
	for id, value := range values {
		if strings.TrimSpace(id) == "" || (len(value.Value) > 0) == (value.VaultRef != nil) {
			return nil, &extensionpkg.InputValidationError{InputID: id, Reason: "supply exactly one value or vault_ref"}
		}
	}
	return values, nil
}
