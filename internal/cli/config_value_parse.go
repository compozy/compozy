package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	shellquote "github.com/kballard/go-shellquote"
	"github.com/spf13/cobra"
)

func parseConfigSetValue(kind configSetValueKind, raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	switch kind {
	case configSetSessionEnv, configSetSessionEnvBinding:
		return parseSessionEnvConfigValue(kind, raw)
	case configSetString:
		return raw, nil
	case configSetBool:
		value, err := strconv.ParseBool(trimmed)
		if err != nil {
			return nil, wrapCLIError("cli: parse bool value %q", err, raw)
		}
		return value, nil
	case configSetInt, configSetInt64, configSetUint64, configSetFloat:
		return parseConfigNumericValue(kind, raw, trimmed)
	case configSetDuration:
		if _, err := time.ParseDuration(trimmed); err != nil {
			return nil, wrapCLIError("cli: parse duration value %q", err, raw)
		}
		return trimmed, nil
	case configSetStringSlice:
		return parseStringSliceValue(trimmed)
	case configSetFloatSlice:
		return parseFloatSliceValue(trimmed)
	case configSetTable:
		return parseConfigSetTableValue(raw, trimmed)
	case configSetScalar, configSetLoopInput:
		return parseConfigScalarValue(kind, raw)
	case configSetStringOrStringSlice:
		if strings.HasPrefix(trimmed, "[") {
			var values []string
			if err := json.Unmarshal([]byte(trimmed), &values); err != nil {
				return nil, wrapCLIError("cli: parse string-or-array value %q", err, raw)
			}
			return values, nil
		}
		return raw, nil
	case configSetACPOptions:
		return parseConfigSetACPOptions(raw, trimmed)
	default:
		return nil, cliErrorf("cli: unsupported config value kind %d", kind)
	}
}

func parseConfigScalarValue(kind configSetValueKind, raw string) (any, error) {
	value := parseLoopValue(raw)
	normalized, err := normalizeConfigSetJSONValue(value)
	if err != nil {
		return nil, wrapCLIError("cli: parse scalar value %q", err, raw)
	}
	switch normalized.(type) {
	case string, bool, int64, float64:
		return normalized, nil
	case map[string]any:
		if kind == configSetLoopInput {
			return normalized, nil
		}
	}
	expected := "a string, boolean, or number"
	if kind == configSetLoopInput {
		expected += ", or object"
	}
	return nil, &cliContextError{render: func(format OutputFormat) string {
		return fmt.Sprintf(format.label("cli: loop input default %q must be %s"), raw, format.label(expected))
	}}
}

func parseConfigSetACPOptions(raw string, trimmed string) (any, error) {
	var decoded any
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return nil, wrapCLIError("cli: parse ACP options %q", err, raw)
	}
	normalized, err := normalizeConfigSetJSONValue(decoded)
	if err != nil {
		return nil, wrapCLIError("cli: normalize ACP options %q", err, raw)
	}
	return compozyconfig.NormalizeToolConfigValue(compozyconfig.ConfigValueACPOptions, normalized)
}

func parseConfigNumericValue(kind configSetValueKind, raw string, trimmed string) (any, error) {
	switch kind {
	case configSetInt:
		value, err := strconv.Atoi(trimmed)
		if err != nil {
			return nil, wrapCLIError("cli: parse integer value %q", err, raw)
		}
		return value, nil
	case configSetInt64:
		value, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return nil, wrapCLIError("cli: parse integer value %q", err, raw)
		}
		return value, nil
	case configSetUint64:
		value, err := strconv.ParseUint(trimmed, 10, 64)
		if err != nil {
			return nil, wrapCLIError("cli: parse unsigned integer value %q", err, raw)
		}
		return value, nil
	case configSetFloat:
		value, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return nil, wrapCLIError("cli: parse float value %q", err, raw)
		}
		return value, nil
	default:
		return nil, cliErrorf("cli: unsupported numeric config value kind %d", kind)
	}
}

func parseConfigSetTableValue(raw string, trimmed string) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(trimmed))
	decoder.UseNumber()

	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return nil, wrapCLIError("cli: parse object %q", err, raw)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, cliErrorf("cli: parse object %q: multiple JSON values", raw)
		}
		return nil, wrapCLIError("cli: parse object %q", err, raw)
	}
	if value == nil {
		return nil, cliErrorf("cli: config object must not be null")
	}

	normalized, err := normalizeConfigSetJSONValue(value)
	if err != nil {
		return nil, wrapCLIError("cli: normalize object %q", err, raw)
	}
	table, ok := normalized.(map[string]any)
	if !ok {
		return nil, cliErrorf("cli: normalize object %q: expected object, got %T", raw, normalized)
	}
	return table, nil
}

func normalizeConfigSetJSONValue(value any) (any, error) {
	switch typed := value.(type) {
	case json.Number:
		integer, err := typed.Int64()
		if err == nil {
			return integer, nil
		}
		floating, floatErr := typed.Float64()
		if floatErr != nil {
			return nil, wrapCLIError("parse JSON number %q", floatErr, typed)
		}
		return floating, nil
	case map[string]any:
		normalized := make(map[string]any, len(typed))
		for key, child := range typed {
			value, err := normalizeConfigSetJSONValue(child)
			if err != nil {
				return nil, wrapCLIError("normalize key %q", err, key)
			}
			normalized[key] = value
		}
		return normalized, nil
	case []any:
		normalized := make([]any, len(typed))
		for index, child := range typed {
			value, err := normalizeConfigSetJSONValue(child)
			if err != nil {
				return nil, wrapCLIError("normalize item %d", err, index)
			}
			normalized[index] = value
		}
		return normalized, nil
	default:
		return value, nil
	}
}

func parseStringSliceValue(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return []string{}, nil
	}
	if strings.HasPrefix(strings.TrimSpace(raw), "[") {
		var values []string
		if err := json.Unmarshal([]byte(raw), &values); err != nil {
			return nil, wrapCLIError("cli: parse string array %q", err, raw)
		}
		return values, nil
	}
	parts := strings.Split(raw, ",")
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values, nil
}

func parseFloatSliceValue(raw string) ([]float64, error) {
	var values []float64
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, wrapCLIError("cli: parse float array %q", err, raw)
	}
	return values, nil
}

func runConfigEditor(cmd *cobra.Command, deps commandDeps, path string) error {
	editor := strings.TrimSpace(deps.getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(deps.getenv("EDITOR"))
	}
	if editor == "" {
		return errors.New("cli: config edit requires VISUAL or EDITOR")
	}
	parts, err := shellquote.Split(editor)
	if err != nil {
		return fmt.Errorf("cli: parse config editor command: %w", err)
	}
	if len(parts) == 0 {
		return errors.New("cli: config editor command is empty")
	}
	//nolint:gosec // VISUAL/EDITOR intentionally selects the local editor for config edit.
	editorCmd := exec.CommandContext(cmd.Context(), parts[0], append(parts[1:], path)...)
	editorCmd.Stdin = os.Stdin
	editorCmd.Stdout = cmd.OutOrStdout()
	editorCmd.Stderr = cmd.ErrOrStderr()
	if err := editorCmd.Run(); err != nil {
		return fmt.Errorf("cli: run config editor %q: %w", parts[0], err)
	}
	return nil
}
