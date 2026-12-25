package config

import (
	"fmt"
	"path/filepath"
	"strings"
)

// ValidateVertexCommand checks the effective command, including discovery and hook replacements.
func (p ProviderConfig) ValidateVertexCommand(name, command string) error {
	if !p.VertexEnabled() || strings.TrimSpace(command) == "" {
		return nil
	}
	parsed, err := ParseLaunchCommand(command)
	if err != nil {
		return fmt.Errorf("providers.%s.command: %w", name, err)
	}
	for _, assignment := range parsed.Environment {
		key, _, _ := strings.Cut(assignment, "=")
		if err := validateVertexAssignment(
			name,
			key,
			p.EffectiveHomePolicy() == ProviderHomePolicyIsolated,
		); err != nil {
			return err
		}
	}
	executable, args := parsed.Executable, parsed.Args
	for strings.TrimSuffix(strings.ToLower(filepath.Base(executable)), ".exe") == "env" {
		executable, args, err = vertexEnvCommand(name, args)
		if err != nil {
			return err
		}
	}
	return nil
}

func validateVertexAssignment(name, key string, protectSelectors bool) error {
	upper := strings.ToUpper(key)
	if vertexReservedEnvironment(upper) || upper == "GEMINI_CLI_HOME" || upper == "GEMINI_MODEL" ||
		protectSelectors && VertexADCSelector(upper) {
		return fmt.Errorf("providers.%s.command assignment %s conflicts with Vertex routing", name, key)
	}
	return nil
}

// An env wrapper runs after credential preparation. Allow ordinary assignments and unsets,
// but reject options that can replace the environment, change directory or reinterpret argv.
func vertexEnvCommand(name string, args []string) (string, []string, error) {
	options := true
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		var key string
		switch {
		case options && arg == "--":
			options = false
			continue
		case options && (arg == "-u" || arg == "--unset") && len(args) > 0:
			key, args = args[0], args[1:]
		case options && strings.HasPrefix(arg, "--unset="):
			key = strings.TrimPrefix(arg, "--unset=")
		case options && strings.HasPrefix(arg, "-u"):
			key = strings.TrimPrefix(arg, "-u")
		case strings.HasPrefix(arg, "-"):
			return "", nil, fmt.Errorf("providers.%s.command has an unsupported Vertex env option", name)
		case strings.Contains(arg, "="):
			key, _, _ = strings.Cut(arg, "=")
			options = false
		default:
			return arg, args, nil
		}
		if key == "" {
			return "", nil, fmt.Errorf("providers.%s.command has an empty env target", name)
		}
		if err := validateVertexAssignment(name, key, true); err != nil {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("providers.%s.command: %w", name, ErrCommandMissingExecutable)
}
