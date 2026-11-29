package daemon

import (
	"maps"
	"slices"
	"testing"

	config "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/subprocess"
)

func TestOpenCodeWindowsUsageEnv(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		homePolicy config.ProviderHomePolicy
		command    string
		profile    string
	}{
		{
			name:       "Should reject the inherited home when an isolated route unsets XDG_DATA_HOME UT-001",
			homePolicy: config.ProviderHomePolicyIsolated,
			command:    "env -u XDG_DATA_HOME opencode acp",
		},
		{
			name:       "Should honor a profile assigned by the isolated route UT-002",
			homePolicy: config.ProviderHomePolicyIsolated,
			command:    "env -u XDG_DATA_HOME USERPROFILE=owned opencode acp",
			profile:    "owned",
		},
		{
			name:       "Should preserve the operator home by default UT-003",
			homePolicy: config.ProviderHomePolicyOperator,
			command:    "opencode acp",
			profile:    "operator",
		},
		{
			name:       "Should honor an operator route that clears the environment UT-004",
			homePolicy: config.ProviderHomePolicyOperator,
			command:    "env -i opencode acp",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			env := []string{"XDG_DATA_HOME=managed"}
			baseEnv := []string{"USERPROFILE=operator"}
			if tc.homePolicy == config.ProviderHomePolicyIsolated {
				env = append(env, baseEnv...)
			}
			parsed, err := config.ParseLaunchCommand(tc.command)
			if err != nil {
				t.Fatal(err)
			}
			env = openCodeWindowsUsageEnv(env, baseEnv, tc.homePolicy)
			env, _, _, err = applyLaunchEnvironment(env, parsed)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := subprocess.LookupEnv(env, "USERPROFILE"); got != tc.profile {
				t.Fatalf("USERPROFILE = %q, want %q", got, tc.profile)
			}
		})
	}
}

func TestApplyLaunchEnvironment(t *testing.T) {
	t.Parallel()
	daemonEnv := []string{"HOME=/daemon", "ARGV0=claude", "CLAUDE_CONFIG_DIR=/inherited"}
	cases := []struct {
		name           string
		command        string
		owned          []string
		env            []string
		wantExecutable string
		wantArgs       []string
	}{
		{
			name:           "Should own a leading selector before an env prefix UT-001",
			command:        "CLAUDE_CONFIG_DIR=/b env -u ARGV0 claude-agent-acp",
			owned:          []string{"CLAUDE_CONFIG_DIR"},
			env:            []string{"HOME=/daemon", "CLAUDE_CONFIG_DIR=/b"},
			wantExecutable: "claude-agent-acp",
		},
		{
			name:           "Should own a selector assigned inside the env prefix UT-001",
			command:        "env -u ARGV0 CLAUDE_CONFIG_DIR=/b claude-agent-acp --debug",
			owned:          []string{"CLAUDE_CONFIG_DIR"},
			env:            []string{"HOME=/daemon", "CLAUDE_CONFIG_DIR=/b"},
			wantExecutable: "claude-agent-acp",
			wantArgs:       []string{"--debug"},
		},
		{
			name:           "Should not own an empty assignment UT-002",
			command:        "CLAUDE_CONFIG_DIR= claude-agent-acp --debug",
			env:            []string{"HOME=/daemon", "ARGV0=claude", "CLAUDE_CONFIG_DIR="},
			wantExecutable: "claude-agent-acp",
			wantArgs:       []string{"--debug"},
		},
		{
			name:           "Should drop ownership of a later unset UT-002",
			command:        "env CLAUDE_CONFIG_DIR=/x -u CLAUDE_CONFIG_DIR claude-agent-acp",
			env:            []string{"HOME=/daemon", "ARGV0=claude"},
			wantExecutable: "claude-agent-acp",
		},
		{
			name:           "Should not own an inherited value removed by env -u UT-002",
			command:        "env -u CLAUDE_CONFIG_DIR claude-agent-acp",
			env:            []string{"HOME=/daemon", "ARGV0=claude"},
			wantExecutable: "claude-agent-acp",
		},
		{
			name:           "Should own only assignments after env -i UT-003",
			command:        "CODEX_HOME=/lost env -i HOME=/h CLAUDE_CONFIG_DIR=/b claude-agent-acp",
			owned:          []string{"CLAUDE_CONFIG_DIR", "HOME"},
			env:            []string{"HOME=/h", "CLAUDE_CONFIG_DIR=/b"},
			wantExecutable: "claude-agent-acp",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			parsed, err := config.ParseLaunchCommand(tc.command)
			if err != nil {
				t.Fatal(err)
			}
			env, owned, command, err := applyLaunchEnvironment(slices.Clone(daemonEnv), parsed)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Sorted(maps.Keys(owned)); !slices.Equal(got, tc.owned) {
				t.Fatalf("owned = %v, want %v", got, tc.owned)
			}
			if !slices.Equal(env, tc.env) {
				t.Fatalf("env = %v, want %v", env, tc.env)
			}
			if command.Executable != tc.wantExecutable || !slices.Equal(command.Args, tc.wantArgs) {
				t.Fatalf(
					"command = %q %v, want %q %v",
					command.Executable,
					command.Args,
					tc.wantExecutable,
					tc.wantArgs,
				)
			}
		})
	}
}
