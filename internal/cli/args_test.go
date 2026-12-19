package cli

import (
	"strings"
	"testing"
)

func TestExactOneNonBlankArgRejectsBlankArgument(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{
			name: "Should reject blank role name",
			args: []string{"roles", "show", ""},
		},
		{
			name: "Should reject whitespace session id",
			args: []string{"session", "status", "   "},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), tt.args...)
			if err == nil || !strings.Contains(err.Error(), "cannot be blank") {
				t.Fatalf("executeRootCommand(%v) error = %v, want cannot be blank", tt.args, err)
			}
		})
	}
}

func TestPositionalArgumentLanguage(t *testing.T) {
	t.Run("Should keep the command path and argument position", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), "resource", "get", "agent", " ")
		assertErrorContains(t, err, `argument 2 for "compozy resource get" cannot be blank`)
		got, ok := renderHumanExecutionError(err)
		if !ok || !strings.Contains(got, `o argumento 2 de "compozy resource get" não pode ficar em branco`) {
			t.Fatalf("human argument error = %q", got)
		}
	})

	t.Run("Should distinguish one required argument from several without changing Cobra errors", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"session", "status"}, "exige 1 argumento e recebeu 0"},
			{
				[]string{"resource", "get", "agent"},
				"exige 2 argumentos e recebeu 1", //nolint:misspell // pt-BR catalog text
			},
			{
				[]string{"session", "input", "steer", "a", "b"},
				"exige 3 argumentos e recebeu 2", //nolint:misspell // pt-BR catalog text
			},
		} {
			_, _, err := executeRootCommand(t, newTestDeps(t, &stubClient{}), tc.args...)
			assertErrorContains(t, err, "arg(s), received")
			got, ok := renderHumanExecutionError(err)
			if !ok || !strings.Contains(got, tc.want) {
				t.Fatalf("args = %v, human error = %q", tc.args, got)
			}
		}
	})
}
