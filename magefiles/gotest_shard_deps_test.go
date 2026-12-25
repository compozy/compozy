//go:build mage

package main

import "testing"

func TestIntegrationUnitShardDeps(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		invocations []goUnitTestInvocation
		want        unitShardDeps
	}{
		{
			name:        "Should require nothing for pure Go unit packages",
			invocations: []goUnitTestInvocation{{packages: []string{"github.com/compozy/compozy/internal/session"}}},
			want:        unitShardDeps{},
		},
		{
			name:        "Should fail closed and require all dependencies when unsharded",
			invocations: []goUnitTestInvocation{{packages: []string{goAllPackagesPattern}}},
			want: unitShardDeps{
				NeedsBun:     true,
				NeedsBunDeps: true,
				NeedsZsh:     true,
				NeedsFish:    true,
			},
		},
		{
			name:        "Should require bun binary without workspace deps for open-design",
			invocations: []goUnitTestInvocation{{packages: []string{openDesignExtPkg}}},
			want:        unitShardDeps{NeedsBun: true},
		},
		{
			name:        "Should require bun and workspace deps for codegen packages",
			invocations: []goUnitTestInvocation{{packages: []string{compozyCodegenPkg}}},
			want:        unitShardDeps{NeedsBun: true, NeedsBunDeps: true},
		},
		{
			name:        "Should require bun and workspace deps for openapits codegen",
			invocations: []goUnitTestInvocation{{packages: []string{openapiTSCodegenPk}}},
			want:        unitShardDeps{NeedsBun: true, NeedsBunDeps: true},
		},
		{
			name:        "Should require only zsh for terminal pty",
			invocations: []goUnitTestInvocation{{packages: []string{terminalPTYPkg}}},
			want:        unitShardDeps{NeedsZsh: true},
		},
		{
			name:        "Should require zsh and fish for sshsetup",
			invocations: []goUnitTestInvocation{{packages: []string{sshSetupPkg}}},
			want:        unitShardDeps{NeedsZsh: true, NeedsFish: true},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := unitShardDepsForInvocations(tc.invocations); got != tc.want {
				t.Fatalf("unitShardDepsForInvocations() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
