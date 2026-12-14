package config

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"strings"

	shellquote "github.com/kballard/go-shellquote"
)

// ErrCommandMissingExecutable reports a command made only of environment assignments.
var ErrCommandMissingExecutable = errors.New("command is missing an executable")

// LaunchCommand separates private leading environment assignments from the executable and arguments.
type LaunchCommand struct {
	Executable  string
	Args        []string
	Environment []string
}

// ParseLaunchCommand splits one shell-style launch command without executing a shell.
// Leading NAME=value tokens become private environment forwarded literally: there is no
// "~" or variable expansion. Errors are unprefixed ("parse command: …" or
// ErrCommandMissingExecutable) so callers attach their own path or subsystem prefix.
// providerauth.ParseCommand delegates here; this is the single launch-command grammar.
func ParseLaunchCommand(command string) (LaunchCommand, error) {
	argv, err := shellquote.Split(command)
	if err != nil {
		return LaunchCommand{}, fmt.Errorf("parse command: %w", err)
	}
	if len(argv) == 0 {
		return LaunchCommand{}, errors.New("command is empty")
	}

	parsed := LaunchCommand{}
	executableIndex := 0
	for executableIndex < len(argv) && isEnvironmentAssignment(argv[executableIndex]) {
		parsed.Environment = append(parsed.Environment, argv[executableIndex])
		executableIndex++
	}
	if executableIndex == len(argv) {
		return LaunchCommand{}, ErrCommandMissingExecutable
	}
	parsed.Executable = argv[executableIndex]
	parsed.Args = append([]string(nil), argv[executableIndex+1:]...)
	return parsed, nil
}

// CommandFingerprint correlates launch routes without exposing secret-bearing command
// text. Events, logs, transcript markers, and projections all use this one function.
func CommandFingerprint(command string) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(command)))
}

func isEnvironmentAssignment(value string) bool {
	name, _, ok := strings.Cut(value, "=")
	if !ok || name == "" || !isEnvironmentNameStart(name[0]) {
		return false
	}
	for index := 1; index < len(name); index++ {
		if !isEnvironmentNamePart(name[index]) {
			return false
		}
	}
	return true
}

func isEnvironmentNameStart(value byte) bool {
	return value == '_' || value >= 'A' && value <= 'Z' || value >= 'a' && value <= 'z'
}

func isEnvironmentNamePart(value byte) bool {
	return isEnvironmentNameStart(value) || value >= '0' && value <= '9'
}

// Declares matches environment targets with the child platform's key semantics.
func (env SessionEnv) Declares(name string) bool {
	if _, ok := env[name]; ok {
		return true
	}
	if runtime.GOOS == "windows" {
		for key := range env {
			if strings.EqualFold(key, name) {
				return true
			}
		}
	}
	return false
}

// LaunchCommand removes only assignments superseded by the declared environment.
func (declarations SessionEnv) LaunchCommand(command string) (string, error) {
	if len(declarations) == 0 {
		return command, nil
	}
	parsed, err := ParseLaunchCommand(command)
	if err != nil {
		return "", fmt.Errorf("config: parse declared environment command: %w", err)
	}
	kept := make([]string, 0, len(parsed.Environment)+1+len(parsed.Args))
	for _, assignment := range parsed.Environment {
		name, _, _ := strings.Cut(assignment, "=")
		if !declarations.Declares(name) {
			kept = append(kept, assignment)
		}
	}
	kept = append(kept, parsed.Executable)
	kept = append(kept, parsed.Args...)
	return shellquote.Join(kept...), nil
}
