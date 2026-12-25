package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/vault"
	"github.com/spf13/cobra"
	keyring "github.com/zalando/go-keyring"
)

type memoryCredentialKeyring struct {
	values map[string]string
}

func (k *memoryCredentialKeyring) Get(service, user string) (string, error) {
	value, ok := k.values[service+"\x00"+user]
	if !ok {
		return "", keyring.ErrNotFound
	}
	return value, nil
}

func (k *memoryCredentialKeyring) Set(service, user, password string) error {
	k.values[service+"\x00"+user] = password
	return nil
}

func (k *memoryCredentialKeyring) Delete(service, user string) error {
	key := service + "\x00" + user
	if _, ok := k.values[key]; !ok {
		return keyring.ErrNotFound
	}
	delete(k.values, key)
	return nil
}

func TestVaultCommands(t *testing.T) {
	t.Parallel()
	t.Run("Should migrate a real vault and remove the file key only with an explicit flag", func(t *testing.T) {
		t.Parallel()
		deps := newTestDeps(t, &stubClient{})
		deps.vaultKeyring = &memoryCredentialKeyring{values: map[string]string{}}
		home, err := deps.resolveHome()
		if err != nil {
			t.Fatal(err)
		}
		db, err := openLocalGlobalDatabase(t.Context(), home.DatabaseFile, "vault migration test")
		if err != nil {
			t.Fatal(err)
		}
		service, err := vault.NewService(
			db,
			vault.NewFileKeyProvider(home.HomeDir, func(string) (string, bool) { return "", false }),
		)
		if err == nil {
			_, err = service.PutSecret(
				t.Context(),
				"vault:providers/custom/token",
				"token",
				"cli-migration-secret-canary",
			)
		}
		if err := errors.Join(err, db.Close(t.Context())); err != nil {
			t.Fatal(err)
		}
		failedDeps := deps
		failedDeps.removeFile = func(string) error { return errors.New("file removal refused") }
		if _, _, err := executeRootCommand(
			t,
			failedDeps,
			"vault",
			"key",
			"migrate",
			"--remove-file-key",
		); err == nil ||
			!strings.Contains(err.Error(), "file removal refused") {
			t.Fatalf("migration error = %v, want file removal refusal", err)
		}
		unchanged, err := compozyconfig.LoadGlobalConfig(home)
		if err != nil || unchanged.Vault.KeyProvider != "file" {
			t.Fatal("failed migration changed provider", err)
		}
		if len(deps.vaultKeyring.(*memoryCredentialKeyring).values) != 0 {
			t.Fatal("failed migration retained a new OS entry")
		}
		if err := vault.RequireKeyringMigration(home.HomeDir); err == nil {
			t.Fatal("failed migration retained its opt-in receipt")
		}
		for attempt := range 3 {
			args := []string{"vault", "key", "migrate", "-o", "json"}
			if attempt > 0 {
				args = append(args, "--remove-file-key")
			}
			output, _, err := executeRootCommand(t, deps, args...)
			if err != nil {
				t.Fatal(err)
			}
			var result vaultKeyMigrationResult
			if err := json.Unmarshal([]byte(output), &result); err != nil {
				t.Fatal(err)
			}
			if result.Provider != "os-keyring" || result.VerifiedRecords != 1 ||
				result.FileKeyRetained != (attempt == 0) {
				t.Fatalf("unexpected migration result: %#v", result)
			}
			if strings.Contains(output, "cli-migration-secret-canary") {
				t.Fatal("migration output leaked a secret")
			}
			cfg, err := compozyconfig.LoadGlobalConfig(home)
			if err != nil || cfg.Vault.KeyProvider != "os-keyring" {
				t.Fatal("provider selection was not committed", err)
			}
		}
		if _, err := os.Stat(filepath.Join(home.HomeDir, "vault.key")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("explicit file key removal failed", err)
		}
	})
	t.Run("Should treat missing stdin as optional input", func(t *testing.T) {
		t.Parallel()
		if content, err := readOptionalCommandInput(t.Context(), nil, nil); err != nil || content != "" {
			t.Fatalf("optional stdin = %q, %v, want empty input", content, err)
		}
	})

	t.Run("Should list vault metadata with filters and jsonl output", func(t *testing.T) {
		t.Parallel()

		deps := newTestDeps(t, &stubClient{
			listVaultSecretsFn: func(_ context.Context, query VaultListQuery) ([]VaultRecord, error) {
				if query.Prefix != "vault:sessions/sess-1/" || query.Namespace != "sessions" {
					t.Fatalf("ListVaultSecrets() query = %#v, want session prefix and namespace", query)
				}
				return []VaultRecord{
					{
						Ref:       "vault:sessions/sess-1/github-token",
						Namespace: "sessions",
						Kind:      "token",
						Present:   true,
						UpdatedAt: fixedTestNow,
					},
					{
						Ref:       "vault:sessions/sess-1/slack-token",
						Namespace: "sessions",
						Kind:      "token",
						Present:   true,
						UpdatedAt: fixedTestNow,
					},
				}, nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"vault",
			"list",
			"--prefix",
			"vault:sessions/sess-1/",
			"--namespace",
			"sessions",
			"-o",
			"jsonl",
		)
		if err != nil {
			t.Fatalf("vault list jsonl error = %v", err)
		}

		lines := strings.Split(strings.TrimSpace(stdout), "\n")
		if len(lines) != 2 {
			t.Fatalf("vault list jsonl lines = %d, want 2: %q", len(lines), stdout)
		}
		var decoded VaultRecord
		if err := json.Unmarshal([]byte(lines[0]), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(first vault line) error = %v", err)
		}
		if decoded.Ref != "vault:sessions/sess-1/github-token" || decoded.Kind != "token" || !decoded.Present {
			t.Fatalf("decoded first vault line = %#v", decoded)
		}
	})

	t.Run("Should put vault secret from stdin without printing plaintext", func(t *testing.T) {
		t.Parallel()

		var captured PutVaultSecretRequest
		deps := newTestDeps(t, &stubClient{
			putVaultSecretFn: func(_ context.Context, request PutVaultSecretRequest) (VaultRecord, error) {
				captured = request
				return VaultRecord{
					Ref:       request.Ref,
					Namespace: "sessions",
					Kind:      request.Kind,
					Present:   true,
					CreatedAt: fixedTestNow,
					UpdatedAt: fixedTestNow,
				}, nil
			},
		})

		cmd := newRootCommand(deps)
		var stdout strings.Builder
		cmd.SetOut(&stdout)
		cmd.SetIn(strings.NewReader("super-secret-token\n"))
		cmd.SetArgs([]string{
			"vault",
			"put",
			"vault:sessions/sess-1/github-token",
			"--kind",
			"token",
			"--value-stdin",
			"-o",
			"json",
		})

		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("vault put error = %v", err)
		}
		if captured.Ref != "vault:sessions/sess-1/github-token" ||
			captured.Kind != "token" ||
			captured.SecretValue != "super-secret-token" {
			t.Fatalf("captured vault put request = %#v", captured)
		}
		if strings.Contains(stdout.String(), "super-secret-token") {
			t.Fatalf("vault put output leaked plaintext: %s", stdout.String())
		}
		var decoded VaultRecord
		if err := json.Unmarshal([]byte(stdout.String()), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(vault put) error = %v", err)
		}
		if decoded.Ref != captured.Ref || !decoded.Present {
			t.Fatalf("decoded vault put = %#v, want stored metadata", decoded)
		}
	})

	t.Run("Should delete vault secret and render deleted status", func(t *testing.T) {
		t.Parallel()

		var deletedRef string
		deps := newTestDeps(t, &stubClient{
			deleteVaultSecretFn: func(_ context.Context, ref string) error {
				deletedRef = ref
				return nil
			},
		})

		stdout, _, err := executeRootCommand(
			t,
			deps,
			"vault",
			"delete",
			"vault:sessions/sess-1/github-token",
			"-o",
			"json",
		)
		if err != nil {
			t.Fatalf("vault delete error = %v", err)
		}
		if deletedRef != "vault:sessions/sess-1/github-token" {
			t.Fatalf("DeleteVaultSecret() ref = %q, want session ref", deletedRef)
		}
		var decoded vaultDeleteRecord
		if err := json.Unmarshal([]byte(stdout), &decoded); err != nil {
			t.Fatalf("json.Unmarshal(vault delete) error = %v", err)
		}
		if decoded.Ref != deletedRef || decoded.Status != "deleted" {
			t.Fatalf("decoded vault delete = %#v", decoded)
		}
	})
}

func TestVaultLanguage(t *testing.T) {
	t.Run(
		"Should preserve secret metadata and machine dates when rendering the Vault in Portuguese",
		func(t *testing.T) {
			t.Setenv("COMPOZY_LANG", cliPortuguese)
			record := VaultRecord{Ref: "vault:sessions/active", Namespace: "active", Kind: "deleted",
				Present: true, UpdatedAt: fixedTestNow}
			bundle := vaultRecordBundle(record)
			human, err := bundle.human()
			if err != nil || !strings.Contains(human, "Segredo do cofre") || !strings.Contains(human, "deleted") ||
				!strings.Contains(human, "03/04/2026") || !strings.Contains(human, "sim") {
				t.Fatalf("human Vault record = %q, %v", human, err)
			}
			toon, err := bundle.toon()
			if err != nil || !strings.Contains(toon, "true") || !strings.Contains(toon, formatTime(fixedTestNow)) {
				t.Fatalf("TOON Vault record = %q, %v", toon, err)
			}
		},
	)
	t.Run("Should retain machine warnings after rendering a localized key migration", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		result := vaultKeyMigrationResult{Provider: compozyconfig.VaultKeyProviderOSKeyring,
			VerifiedRecords: 1234, FileKeyRetained: true}
		var primary error
		recordVaultMigrationCleanup(&result, &primary, errors.New("busy"), "close database")
		human, err := result.human()
		if err != nil || !strings.Contains(human, "Registros verificados: 1.234") ||
			!strings.Contains(human, "Chave em arquivo mantida: sim") ||
			!strings.Contains(human, "fechar o banco de dados") {
			t.Fatalf("human migration = %q, %v", human, err)
		}
		if len(result.Warnings) != 1 || result.Warnings[0] != "Migration committed, but could not close database." {
			t.Fatalf("machine warnings = %q", result.Warnings)
		}
	})
}

func TestProfileSecretLanguage(t *testing.T) {
	t.Run("Should accept Portuguese confirmation and retain profile and provider names", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		deps := newTestDeps(t, &stubClient{})
		deps.inputIsTerminal = func(io.Reader) bool { return true }
		cmd := newRootCommand(deps)
		var prompt strings.Builder
		cmd.SetErr(&prompt)
		cmd.SetIn(strings.NewReader("sim\n"))
		profile := contract.Profile{Name: "default", WorkItems: 1}
		parsed := parsedSecretPath{owner: "active"}
		if err := confirmProfileSecretRemoval(cmd, deps, profile, parsed, false); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(prompt.String(), "default tem 1 item de trabalho que pode usar active") ||
			!strings.Contains(prompt.String(), "não terão uma credencial salva. Remover? [s/N]") {
			t.Fatalf("prompt = %q", prompt.String())
		}
	})
	t.Run("Should keep removal warnings in English for scripts", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		profile := contract.Profile{Name: "active", WorkItems: 1234}
		parsed := parsedSecretPath{owner: "queued"}
		bundle := secretMutationBundle(
			profile,
			parsed,
			"vault:profiles/active/providers/queued/key",
			lifecycleRemovedKey,
		)
		human, err := bundle.human()
		if err != nil || !strings.Contains(human, "active tem 1.234 itens de trabalho que usam queued") ||
			!strings.Contains(human, "usarão a chave do usuário") {
			t.Fatalf("human warning = %q, %v", human, err)
		}
		toon, err := bundle.toon()
		if err != nil || !strings.Contains(toon, "active has 1234 work items using queued") {
			t.Fatalf("TOON warning = %q, %v", toon, err)
		}
	})
}

func TestProfileSecretCommandContract(t *testing.T) {
	t.Parallel()

	t.Run("Should complete profile secret set without exposing plaintext [E2E-007]", func(t *testing.T) {
		t.Parallel()

		var captured PutVaultSecretRequest
		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{putVaultSecretFn: func(
				_ context.Context,
				request PutVaultSecretRequest,
			) (VaultRecord, error) {
				captured = request
				return VaultRecord{Ref: request.Ref, Kind: request.Kind, Present: true}, nil
			}}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		cmd := newRootCommand(newTestDeps(t, client))
		var stdout strings.Builder
		cmd.SetOut(&stdout)
		cmd.SetIn(strings.NewReader("profile-secret\n"))
		cmd.SetArgs([]string{
			"--profile", "marketing", "secret", "set", "providers/openai/api_key",
			"--value-stdin", "-o", "json",
		})
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatalf("secret set profile override error = %v", err)
		}
		if captured.Ref != "vault:profiles/marketing/providers/openai/api_key" ||
			captured.SecretValue != "profile-secret" {
			t.Fatalf("profile secret set request = %#v", captured)
		}
		if strings.Contains(stdout.String(), "profile-secret") {
			t.Fatalf("secret set output leaked plaintext: %s", stdout.String())
		}
		var record secretMutationRecord
		if err := json.Unmarshal([]byte(stdout.String()), &record); err != nil {
			t.Fatalf("decode secret set profile output: %v", err)
		}
		if record.Ref != captured.Ref || record.Profile != "marketing" || record.Status != "saved" {
			t.Fatalf("secret set profile output = %#v", record)
		}
	})

	t.Run(
		"Should bind non-default secrets to the active profile and default secrets to user scope",
		func(t *testing.T) {
			t.Parallel()

			parsed, err := parseSecretPath("providers/openai/api_key")
			if err != nil {
				t.Fatalf("parseSecretPath() error = %v", err)
			}
			marketingRef, err := secretRefForProfile("marketing", parsed)
			if err != nil {
				t.Fatalf("secretRefForProfile(marketing) error = %v", err)
			}
			if got, want := marketingRef, "vault:profiles/marketing/providers/openai/api_key"; got != want {
				t.Fatalf("marketing ref = %q, want %q", got, want)
			}
			defaultRef, err := secretRefForProfile("default", parsed)
			if err != nil {
				t.Fatalf("secretRefForProfile(default) error = %v", err)
			}
			if got, want := defaultRef, "vault:providers/openai/api_key"; got != want {
				t.Fatalf("default ref = %q, want %q", got, want)
			}
		},
	)

	t.Run("Should refuse process environment imports for profile scope", func(t *testing.T) {
		t.Parallel()

		cmd := &cobra.Command{}
		_, err := readProfileSecretValue(
			cmd,
			commandDeps{getenv: func(string) string { return "secret" }},
			"marketing",
			"OPENAI_API_KEY",
			false,
		)
		assertErrorContains(t, err, "process environment is shared")
	})

	t.Run("Should render profile environment refusal as a structured error [E2E-007]", func(t *testing.T) {
		t.Parallel()

		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active"},
				{Name: "marketing", State: "active"},
			}},
		}
		deps := newTestDeps(t, client)
		deps.getenv = func(key string) string {
			if key == "OPENAI_API_KEY" {
				return "profile-secret"
			}
			return ""
		}
		exitCode, _, stderr := executeRootCommandWithExit(
			t, deps,
			"--profile", "marketing", "secret", "set", "providers/openai/api_key",
			"--from-env", "OPENAI_API_KEY", "-o", "json",
		)
		if exitCode != 1 {
			t.Fatalf("secret set --from-env exit = %d, want 1", exitCode)
		}
		var payload contract.ProfileErrorPayload
		if err := json.Unmarshal([]byte(stderr), &payload); err != nil {
			t.Fatalf("decode structured profile env refusal: %v; stderr=%q", err, stderr)
		}
		if payload.Error.Code != "profile_secret_env_forbidden" ||
			!strings.Contains(payload.Error.Action, "--value-stdin") {
			t.Fatalf("profile env refusal = %#v", payload)
		}
	})

	t.Run(
		"Should return the owned-work fallback warning after confirmed removal [IT-048][E2E-007]",
		func(t *testing.T) {
			t.Parallel()

			deletedRef := ""
			client := &profileAwareStubClient{
				stubClient: withWorkspaceResolution(&stubClient{deleteVaultSecretFn: func(
					_ context.Context,
					ref string,
				) error {
					deletedRef = ref
					return nil
				}}),
				profileClientStub: &profileClientStub{profiles: []contract.Profile{
					{Name: "default", State: "active"},
					{Name: "marketing", State: "active", WorkItems: 3},
				}},
			}
			stdout, _, err := executeRootCommand(
				t,
				newTestDeps(t, client),
				"--profile", "marketing",
				"secret", "rm", "providers/openai/api_key",
				"--yes",
				"-o", "json",
			)
			if err != nil {
				t.Fatalf("secret rm profile override error = %v", err)
			}
			if deletedRef != "vault:profiles/marketing/providers/openai/api_key" {
				t.Fatalf("DeleteVaultSecret() ref = %q", deletedRef)
			}
			var record secretMutationRecord
			if err := json.Unmarshal([]byte(stdout), &record); err != nil {
				t.Fatalf("decode secret rm profile output: %v", err)
			}
			if record.Status != "removed" || record.Profile != "marketing" || len(record.Warnings) != 1 ||
				!strings.Contains(record.Warnings[0], "future runs fall back to the user key") {
				t.Fatalf("secret rm profile output = %#v, want owned-work fallback warning", record)
			}
		},
	)

	t.Run("Should explain that default credential removal has no saved fallback", func(t *testing.T) {
		t.Parallel()

		client := &profileAwareStubClient{
			stubClient: withWorkspaceResolution(&stubClient{
				deleteVaultSecretFn: func(_ context.Context, ref string) error {
					if ref != "vault:providers/openai/api_key" {
						t.Fatalf("DeleteVaultSecret() ref = %q, want user credential", ref)
					}
					return nil
				},
			}),
			profileClientStub: &profileClientStub{profiles: []contract.Profile{
				{Name: "default", State: "active", WorkItems: 3},
			}},
		}
		stdout, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"--profile", "default", "secret", "rm", "providers/openai/api_key", "--yes", "-o", "json",
		)
		if err != nil {
			t.Fatalf("secret rm default credential error = %v", err)
		}
		var record secretMutationRecord
		if err := json.Unmarshal([]byte(stdout), &record); err != nil {
			t.Fatalf("decode secret rm default output: %v", err)
		}
		if len(record.Warnings) != 1 || !strings.Contains(record.Warnings[0], "future runs have no saved credential") ||
			strings.Contains(record.Warnings[0], "fall back to the user key") {
			t.Fatalf("secret rm default output = %#v, want no-fallback warning", record)
		}
	})
}
