package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/extensioninput"
	"github.com/compozy/compozy/internal/marketplace"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/vault"
)

func TestExtensionSecretsValidationIsMutationFree(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		req  contract.SetExtensionSecretsRequest
		want error
	}{
		{
			name: "Should reject undeclared environment names",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "OTHER_KEY", Value: new("value")},
			}},
			want: extensionpkg.ErrExtensionEnvBindingUndeclared,
		},
		{
			name: "Should reject an MCP Vault namespace",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "API_KEY", VaultRef: new("vault:mcp/global/linear/env/API_KEY")},
			}},
			want: extensionpkg.ErrExtensionEnvBindingInvalid,
		},
		{
			name: "Should reject a dangling extension Vault ref",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "API_KEY", VaultRef: new("vault:extensions/global/kit/env/missing")},
			}},
			want: extensionpkg.ErrExtensionEnvBindingDangling,
		},
		{
			name: "Should reject value and ref together",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "API_KEY",
					Value: new("value"), VaultRef: new("vault:extensions/global/kit/env/API_KEY"),
				},
			}},
			want: extensionpkg.ErrExtensionEnvBindingInvalid,
		},
		{
			name: "Should reject a partial remote header mapping",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "API_KEY", Value: new("value"), MCPServer: "deployment-api"},
			}},
			want: extensionpkg.ErrExtensionEnvBindingInvalid,
		},
		{
			name: "Should reject an undeclared remote MCP server",
			req: contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{
					EnvName: "API_KEY", Value: new("value"),
					MCPServer: "deployment-api", HeaderName: "X-Deployment-Key",
				},
			}},
			want: extensionpkg.ErrExtensionEnvBindingInvalid,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			secretVault := newExtensionSecretVaultFake()
			service, bindings := newExtensionSecretsTestService(t, []string{"API_KEY"}, secretVault)
			_, err := service.setExtensionSecretsForProfileInstance(
				testutil.Context(t),
				extensionpkg.GlobalInstanceKey("kit"),
				store.DefaultProfileID,
				testCase.req,
			)
			if !errors.Is(err, testCase.want) {
				t.Fatalf("setExtensionSecretsForProfileInstance() error = %v, want %v", err, testCase.want)
			}
			rows, listErr := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
			if listErr != nil {
				t.Fatalf("ListEnvBindings() error = %v", listErr)
			}
			if len(rows) != 0 || len(secretVault.operations()) != 0 {
				t.Fatalf("validation mutated rows=%#v vault operations=%#v", rows, secretVault.operations())
			}
		})
	}
}

func TestExtensionSecretsRemoteHeaderBinding(t *testing.T) {
	t.Parallel()

	t.Run("Should list set and unset an optional plugin header secret in its exact instance", func(t *testing.T) {
		t.Parallel()
		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
		const input = "DD_API_KEY"
		const value = "fixture-header-value"
		headerTemplates := map[string]string{input: "${DD_API_KEY:-}"}
		runtime, ok := service.runtime.(*fakeExtensionRuntime)
		if !ok {
			t.Fatal("extension runtime is not a fakeExtensionRuntime")
		}
		manifest := runtime.getExt.Manifest
		manifest.Format = extensionpkg.FormatAgentPlugin
		manifest.Inputs = []extensionpkg.ManifestInput{
			{ID: input, Type: "secret", Binding: marketplace.InputBinding{Type: "template", Name: input}},
		}
		manifest.Resources.MCPServers = map[string]extensionpkg.MCPServerConfig{
			"mcp": {Transport: "http", URL: "https://fixture.example.test/v1/mcp", Headers: headerTemplates},
		}
		ctx := t.Context()
		key := extensionpkg.GlobalInstanceKey("kit")
		profile := store.DefaultProfileID
		before, err := service.extensionSecretsForProfileInstance(ctx, key, profile)
		if err != nil || !slices.Equal(before.DeclaredEnv, []string{input}) || len(before.BoundEnvKeys) != 0 {
			t.Fatalf("unbound declared and bound names = %v %v, err = %v", before.DeclaredEnv, before.BoundEnvKeys, err)
		}
		otherRef := vault.ExtensionProfileSecretRef("kit", "another-profile", "", input)
		secretVault.seed(otherRef, "extension-env", "other-fixture-value")
		_, err = service.setExtensionSecretsForProfileInstance(ctx, key, profile,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{{
				EnvName: input, VaultRef: &otherRef,
			}}})
		if !errors.Is(err, extensionpkg.ErrExtensionEnvBindingInvalid) {
			t.Fatalf("cross-profile reference error = %v", err)
		}
		after, err := service.setExtensionSecretsForProfileInstance(ctx, key, profile,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{{
				EnvName: input, Value: new(value),
			}}})
		if err != nil || !slices.Equal(after.BoundEnvKeys, []string{input}) {
			t.Fatalf("bound names = %v, err = %v", after.BoundEnvKeys, err)
		}
		encoded, err := json.Marshal(after)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(encoded, []byte(value)) || bytes.Contains(encoded, []byte("vault:")) {
			t.Fatal("secret presence payload exposed credential material")
		}

		// Simulate a publication made before the CLI write. The scoped read must pick up changes live.
		definition := compozyconfig.MCPServer{
			Headers: headerTemplates, InputValues: map[string]compozyconfig.MCPInputValue{input: {}},
		}
		publicationRuntime := &resourceSnapshotRuntime{
			fakeExtensionRuntime: runtime, fallback: runtime.getExt,
		}
		state := &bootState{extensionEnvBindings: bindings, extensions: publicationRuntime}
		assertHeader := func(profileID, workspaceID, want string) {
			t.Helper()
			server := cloneDaemonMCPServer(definition)
			resourceKey := extensionpkg.ProfileInstanceKey(key.Name, store.DefaultProfileID, workspaceID)
			if err := projectAgentPluginHeaderInputs(ctx, state, &server, resourceKey, profileID); err != nil {
				t.Fatal(err)
			}
			rendered, _, err := server.RenderInputs(func(ref string) (string, error) {
				return secretVault.ResolveRef(ctx, ref)
			})
			if err != nil || rendered.Headers[input] != want {
				t.Fatal("unexpected credential in the scoped MCP launch")
			}
			if _, exists := rendered.Headers[input]; exists != (want != "") {
				t.Fatal("credential header presence did not match the scoped binding")
			}
		}
		assertHeader(profile, "", value)
		assertHeader("another-profile", "", "")
		assertHeader(profile, "another-workspace", "")

		// The manager falls back to installation metadata immediately after a secret write.
		publicationRuntime.fallback = &extensionpkg.Extension{Info: extensionpkg.ExtensionInfo{
			Name: key.Name, Format: extensionpkg.FormatAgentPlugin, ManifestPath: writeAgentPluginHeaderFixture(t),
		}}
		assertHeader(profile, "", value)
		if err := service.deleteExtensionSecretForProfileInstance(ctx, key, profile, input); err != nil {
			t.Fatal(err)
		}
		assertHeader(profile, "", "")
	})

	t.Run("Should list and bind a workspace header input without an active plugin runtime", func(t *testing.T) {
		t.Parallel()
		service, _ := newExtensionSecretsTestService(t, nil, newExtensionSecretVaultFake())
		const input = "DD_API_KEY"
		key := extensionpkg.InstanceKey{Name: "kit", WorkspaceID: "workspace-a"}
		profile := store.DefaultProfileID
		snapshot := &extensionpkg.Extension{
			Info: extensionpkg.ExtensionInfo{
				Name: key.Name, Format: extensionpkg.FormatAgentPlugin, ManifestPath: writeAgentPluginHeaderFixture(t),
			},
			Status: extensionpkg.ExtensionStatus{WorkspaceID: key.WorkspaceID},
		}
		service.runtime = &profileReadDevRuntime{ext: snapshot}
		before, err := service.extensionSecretsForProfileInstance(t.Context(), key, profile)
		if err != nil || !slices.Equal(before.DeclaredEnv, []string{input}) || len(before.BoundEnvKeys) != 0 {
			t.Fatalf("unbound declared and bound names = %v %v, err = %v", before.DeclaredEnv, before.BoundEnvKeys, err)
		}
		snapshot.Manifest = nil
		after, err := service.setExtensionSecretsForProfileInstance(t.Context(), key, profile,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{{
				EnvName: input, Value: new("fixture-header-value"),
			}}})
		if err != nil || !slices.Equal(after.BoundEnvKeys, []string{input}) || len(after.Bindings) != 1 ||
			after.Bindings[0].Stale {
			t.Fatalf("bound names = %v, err = %v, want one current workspace binding", after.BoundEnvKeys, err)
		}
	})

	t.Run(
		"Should preserve a native extension credential whose input ID differs from its header template",
		func(t *testing.T) {
			t.Parallel()
			const inputName, inputID = "API_TOKEN", "api-token"
			secretVault := newExtensionSecretVaultFake()
			service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
			runtime, ok := service.runtime.(*fakeExtensionRuntime)
			if !ok {
				t.Fatal("extension runtime is not a fakeExtensionRuntime")
			}
			manifest := runtime.getExt.Manifest
			manifest.Format = extensionpkg.FormatCompozy
			manifest.Inputs = []extensionpkg.ManifestInput{
				{ID: inputID, Type: "secret", Binding: marketplace.InputBinding{Type: "template", Name: inputName}},
			}
			key := extensionpkg.ProfileInstanceKey("kit", store.DefaultProfileID, "")
			ref := vault.ExtensionProfileSecretRef(key.Name, key.ProfileID, "", inputName)
			server := compozyconfig.MCPServer{
				Name: "mcp", Transport: "http", Owner: "extension:kit", URL: "https://fixture.example.test/v1/mcp",
				Headers:     map[string]string{"Authorization": "Bearer ${API_TOKEN:-}"},
				InputValues: map[string]compozyconfig.MCPInputValue{inputName: {SecretRef: ref}},
			}
			state := &bootState{extensionEnvBindings: bindings, extensions: &resourceSnapshotRuntime{
				fakeExtensionRuntime: runtime, fallback: runtime.getExt,
			}}
			if err := projectAgentPluginHeaderInputs(t.Context(), state, &server, key, key.ProfileID); err != nil {
				t.Fatal(err)
			}
			rendered, _, err := server.RenderInputs(func(string) (string, error) { return "fixture-value", nil })
			if err != nil || rendered.Headers["Authorization"] != "Bearer fixture-value" ||
				mcpauth.OAuthCapable(server) {
				t.Fatal("native header credential or its authentication policy changed")
			}
		},
	)

	t.Run("Should persist a profile-scoped remote header binding without exposing secret material", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"PROCESS_SECRET"}, secretVault)
		runtime, ok := service.runtime.(*fakeExtensionRuntime)
		if !ok {
			t.Fatal("extension runtime is not a fakeExtensionRuntime")
		}
		runtime.getExt.Manifest.Resources.MCPServers = map[string]extensionpkg.MCPServerConfig{
			"deployment-api": {
				Transport: "http", URL: "https://deployment.example.test/mcp",
				Headers: map[string]string{"X-Tenant": "acme"},
			},
		}

		payload, err := service.setExtensionSecretsForProfileInstance(
			testutil.Context(t),
			extensionpkg.GlobalInstanceKey("kit"),
			store.DefaultProfileID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{{
				EnvName: "DEPLOYMENT_KEY", Value: new("secret-value"),
				MCPServer: "deployment-api", HeaderName: "X-Deployment-Key",
			}}},
		)
		if err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance() error = %v", err)
		}
		if len(payload.Bindings) != 1 || payload.Bindings[0].EnvName != "DEPLOYMENT_KEY" ||
			payload.Bindings[0].MCPServer != "deployment-api" ||
			payload.Bindings[0].HeaderName != "X-Deployment-Key" || payload.Bindings[0].Stale {
			t.Fatalf("remote binding payload = %#v, want presence-only current mapping", payload)
		}
		rows, err := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
		if err != nil {
			t.Fatalf("ListEnvBindings() error = %v", err)
		}
		if len(rows) != 1 || rows[0].MCPServer != "deployment-api" ||
			rows[0].HeaderName != "X-Deployment-Key" || rows[0].SecretRef == "" {
			t.Fatalf("remote binding rows = %#v, want persisted mapping and opaque ref", rows)
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal(payload) error = %v", err)
		}
		if bytes.Contains(encoded, []byte("secret-value")) || bytes.Contains(encoded, []byte(rows[0].SecretRef)) {
			t.Fatalf("remote binding payload leaked secret material: %s", encoded)
		}
	})
}

func TestExtensionSecretsRollbackUsesSortedForwardAndReverseOrder(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should restore prior values and bindings in reverse order after the third sorted write fails",
		func(t *testing.T) {
			t.Parallel()

			secretVault := newExtensionSecretVaultFake()
			service, bindings := newExtensionSecretsTestService(t, []string{"A_KEY", "B_KEY", "C_KEY"}, secretVault)
			key := extensionpkg.GlobalInstanceKey("kit")
			createdAt := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
			previous := make([]extensionpkg.EnvBinding, 0, 2)
			for _, envName := range []string{"A_KEY", "B_KEY"} {
				ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", envName)
				secretVault.seed(ref, extensionpkg.ExtensionEnvBindingKind, "old-"+envName)
				binding := extensionpkg.EnvBinding{
					ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: envName, SecretRef: ref,
					Kind: extensionpkg.ExtensionEnvBindingKind, CreatedAt: createdAt, UpdatedAt: createdAt,
				}
				if err := bindings.PutEnvBinding(testutil.Context(t), binding); err != nil {
					t.Fatalf("PutEnvBinding(%s) error = %v", envName, err)
				}
				previous = append(previous, binding)
			}
			secretVault.failPutAt = 3
			_, err := service.setExtensionSecretsForProfileInstance(
				testutil.Context(t),
				key,
				store.DefaultProfileID,
				contract.SetExtensionSecretsRequest{
					Bindings: []contract.ExtensionSecretBindingInput{
						{EnvName: "C_KEY", Value: new("new-c")},
						{EnvName: "A_KEY", Value: new("new-a")},
						{EnvName: "B_KEY", Value: new("new-b")},
					},
				},
			)
			if err == nil || !strings.Contains(err.Error(), "injected put failure") {
				t.Fatalf("setExtensionSecretsForProfileInstance() error = %v, want injected failure", err)
			}
			for _, envName := range []string{"A_KEY", "B_KEY"} {
				ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", envName)
				if got := secretVault.value(ref); got != "old-"+envName {
					t.Fatalf("restored %s value = %q, want %q", envName, got, "old-"+envName)
				}
			}
			rows, listErr := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
			if listErr != nil {
				t.Fatalf("ListEnvBindings() error = %v", listErr)
			}
			if len(rows) != len(previous) {
				t.Fatalf("bindings after rollback = %#v, want %#v", rows, previous)
			}
			for index, binding := range rows {
				want := previous[index]
				if binding.EnvName != want.EnvName || binding.SecretRef != want.SecretRef ||
					!binding.CreatedAt.Equal(want.CreatedAt) || !binding.UpdatedAt.Equal(want.UpdatedAt) {
					t.Fatalf("binding[%d] after rollback = %#v, want %#v", index, binding, want)
				}
			}
			refA := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "A_KEY")
			refB := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "B_KEY")
			refC := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "C_KEY")
			wantOperations := []string{
				"put:" + refA,
				"put:" + refB,
				"put:" + refC,
				"delete:" + refC,
				"put:" + refB,
				"put:" + refA,
			}
			if operations := secretVault.operations(); !slices.Equal(operations, wantOperations) {
				t.Fatalf("vault operations = %#v, want %#v", operations, wantOperations)
			}
		},
	)

	t.Run("Should restore the previous value when a Vault write persists before reporting failure", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"API_KEY"}, secretVault)
		key := extensionpkg.GlobalInstanceKey("kit")
		ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "API_KEY")
		secretVault.seed(ref, extensionpkg.ExtensionEnvBindingKind, "old-value")
		previous := extensionpkg.EnvBinding{
			ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: "API_KEY", SecretRef: ref,
			Kind: extensionpkg.ExtensionEnvBindingKind,
		}
		if err := bindings.PutEnvBinding(testutil.Context(t), previous); err != nil {
			t.Fatalf("PutEnvBinding(previous) error = %v", err)
		}
		secretVault.failAfterPersistAt = 1
		_, err := service.setExtensionSecretsForProfileInstance(
			testutil.Context(t), key, store.DefaultProfileID, contract.SetExtensionSecretsRequest{
				Bindings: []contract.ExtensionSecretBindingInput{{EnvName: "API_KEY", Value: new("new-value")}},
			})
		if err == nil || !strings.Contains(err.Error(), "injected post-persist put failure") {
			t.Fatalf("setExtensionSecretsForProfileInstance() error = %v, want post-persist failure", err)
		}
		if got := secretVault.value(ref); got != "old-value" {
			t.Fatalf("secret after failed write = %q, want restored old-value", got)
		}
		rows, listErr := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
		if listErr != nil {
			t.Fatalf("ListEnvBindings() error = %v", listErr)
		}
		if len(rows) != 1 || rows[0].SecretRef != ref {
			t.Fatalf("bindings after failed write = %#v, want previous binding", rows)
		}
	})
}

func TestExtensionSecretsGarbageCollectionAndStaleProjection(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve unrelated bindings during a partial update", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"A_KEY", "B_KEY"}, secretVault)
		for _, envName := range []string{"A_KEY", "B_KEY"} {
			ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", envName)
			secretVault.seed(ref, extensionpkg.ExtensionEnvBindingKind, "old-"+envName)
			if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
				ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: envName, SecretRef: ref,
				Kind: extensionpkg.ExtensionEnvBindingKind,
			}); err != nil {
				t.Fatalf("PutEnvBinding(%s) error = %v", envName, err)
			}
		}
		_, err := service.setExtensionSecretsForProfileInstance(
			testutil.Context(t), extensionpkg.GlobalInstanceKey("kit"), store.DefaultProfileID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "A_KEY", Value: new("new-a")},
			}})
		if err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance() error = %v", err)
		}
		if got := secretVault.value(
			vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "B_KEY"),
		); got != "old-B_KEY" {
			t.Fatalf("unrelated B_KEY value = %q, want preserved", got)
		}
	})

	t.Run("Should delete only unreferenced extension-owned superseded refs", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"A_KEY", "B_KEY"}, secretVault)
		oldRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "shared-old")
		newRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "new-a")
		secretVault.seed(oldRef, extensionpkg.ExtensionEnvBindingKind, "old")
		secretVault.seed(newRef, extensionpkg.ExtensionEnvBindingKind, "new")
		for _, envName := range []string{"A_KEY", "B_KEY"} {
			if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
				ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: envName, SecretRef: oldRef,
				Kind: extensionpkg.ExtensionEnvBindingKind,
			}); err != nil {
				t.Fatalf("PutEnvBinding(%s) error = %v", envName, err)
			}
		}
		_, err := service.setExtensionSecretsForProfileInstance(
			testutil.Context(t), extensionpkg.GlobalInstanceKey("kit"), store.DefaultProfileID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "A_KEY", VaultRef: &newRef},
			}})
		if err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance(first ref change) error = %v", err)
		}
		if got := secretVault.value(oldRef); got != "old" {
			t.Fatalf("shared old ref value = %q, want preserved", got)
		}
		_, err = service.setExtensionSecretsForProfileInstance(
			testutil.Context(t), extensionpkg.GlobalInstanceKey("kit"), store.DefaultProfileID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "B_KEY", VaultRef: &newRef},
			}})
		if err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance(second ref change) error = %v", err)
		}
		if got := secretVault.value(oldRef); got != "" {
			t.Fatalf("unreferenced old ref value = %q, want deleted", got)
		}
	})

	t.Run("Should preserve an unreferenced superseded ref owned by another subsystem", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"API_KEY"}, secretVault)
		foreignRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "foreign-owned")
		nextRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "next")
		secretVault.seed(foreignRef, "foreign_token", "foreign-value")
		secretVault.seed(nextRef, extensionpkg.ExtensionEnvBindingKind, "next-value")
		if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
			ExtensionName: "kit",
			ProfileID:     store.DefaultProfileID,
			EnvName:       "API_KEY",
			SecretRef:     foreignRef,
			Kind:          extensionpkg.ExtensionEnvBindingKind,
		}); err != nil {
			t.Fatalf("PutEnvBinding(foreign ref) error = %v", err)
		}
		_, err := service.setExtensionSecretsForProfileInstance(
			testutil.Context(t),
			extensionpkg.GlobalInstanceKey("kit"),
			store.DefaultProfileID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "API_KEY", VaultRef: &nextRef},
			}},
		)
		if err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance(ref change) error = %v", err)
		}
		if got := secretVault.value(foreignRef); got != "foreign-value" {
			t.Fatalf("foreign ref value = %q, want preserved", got)
		}
	})

	t.Run("Should delete an unreferenced owned secret without resolving its plaintext", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"API_KEY"}, secretVault)
		ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "API_KEY")
		secretVault.seed(ref, extensionpkg.ExtensionEnvBindingKind, "secret-value")
		if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
			ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: "API_KEY", SecretRef: ref,
			Kind: extensionpkg.ExtensionEnvBindingKind,
		}); err != nil {
			t.Fatalf("PutEnvBinding() error = %v", err)
		}
		secretVault.failResolveAt = 1

		if err := service.deleteExtensionSecretForProfileInstance(
			testutil.Context(t),
			extensionpkg.GlobalInstanceKey("kit"),
			store.DefaultProfileID,
			"API_KEY",
		); err != nil {
			t.Fatalf("deleteExtensionSecretForInstance() error = %v", err)
		}
		if got := secretVault.resolveCallCount(); got != 0 {
			t.Fatalf("ResolveRef() calls = %d, want 0", got)
		}
		if got := secretVault.value(ref); got != "" {
			t.Fatalf("deleted secret value = %q, want absent", got)
		}
		rows, err := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
		if err != nil {
			t.Fatalf("ListEnvBindings() error = %v", err)
		}
		if len(rows) != 0 {
			t.Fatalf("bindings after delete = %#v, want none", rows)
		}
	})

	t.Run("Should restore prior deletions and preserve primary and rollback failures", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name       string
			primaryErr error
			configure  func(*extensionSecretVaultFake)
		}{
			{
				name:       "Should restore when metadata inspection fails after one delete",
				primaryErr: errInjectedSecretMetadata,
				configure:  func(vault *extensionSecretVaultFake) { vault.failMetadataAt = 4 },
			},
			{
				name:       "Should restore when plaintext snapshot fails after one delete",
				primaryErr: errInjectedSecretResolve,
				configure:  func(vault *extensionSecretVaultFake) { vault.failResolveAt = 2 },
			},
			{
				name:       "Should restore when the second delete fails",
				primaryErr: errInjectedSecretDelete,
				configure:  func(vault *extensionSecretVaultFake) { vault.failDeleteAt = 2 },
			},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				t.Parallel()

				secretVault := newExtensionSecretVaultFake()
				service, bindings := newExtensionSecretsTestService(
					t,
					[]string{"A_KEY", "B_KEY"},
					secretVault,
				)
				oldARef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "a-old")
				oldBRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "b-old")
				newARef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "a-new")
				newBRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "b-new")
				for _, secret := range []struct {
					envName  string
					oldRef   string
					oldValue string
					newRef   string
					newValue string
				}{
					{envName: "A_KEY", oldRef: oldARef, oldValue: "old-a", newRef: newARef, newValue: "new-a"},
					{envName: "B_KEY", oldRef: oldBRef, oldValue: "old-b", newRef: newBRef, newValue: "new-b"},
				} {
					secretVault.seed(secret.oldRef, extensionpkg.ExtensionEnvBindingKind, secret.oldValue)
					secretVault.seed(secret.newRef, extensionpkg.ExtensionEnvBindingKind, secret.newValue)
					if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
						ExtensionName: "kit", ProfileID: store.DefaultProfileID,
						EnvName: secret.envName, SecretRef: secret.oldRef,
						Kind: extensionpkg.ExtensionEnvBindingKind,
					}); err != nil {
						t.Fatalf("PutEnvBinding(%s) error = %v", secret.envName, err)
					}
				}
				testCase.configure(secretVault)
				secretVault.failAfterPersistAt = 1

				_, err := service.setExtensionSecretsForProfileInstance(
					testutil.Context(t),
					extensionpkg.GlobalInstanceKey("kit"),
					store.DefaultProfileID,
					contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
						{EnvName: "A_KEY", VaultRef: &newARef},
						{EnvName: "B_KEY", VaultRef: &newBRef},
					}},
				)
				if !errors.Is(err, testCase.primaryErr) {
					t.Fatalf(
						"setExtensionSecretsForProfileInstance() error = %v, want primary %v",
						err,
						testCase.primaryErr,
					)
				}
				if !errors.Is(err, errInjectedSecretPostPersistPut) {
					t.Fatalf(
						"setExtensionSecretsForProfileInstance() error = %v, want rollback %v",
						err,
						errInjectedSecretPostPersistPut,
					)
				}
				if got := secretVault.value(oldARef); got != "old-a" {
					t.Fatalf("restored first secret = %q, want old-a", got)
				}
				if got := secretVault.value(oldBRef); got != "old-b" {
					t.Fatalf("preserved second secret = %q, want old-b", got)
				}
				rows, listErr := bindings.ListEnvBindings(testutil.Context(t), "kit", store.DefaultProfileID, "")
				if listErr != nil {
					t.Fatalf("ListEnvBindings() error = %v", listErr)
				}
				if len(rows) != 2 || rows[0].SecretRef != oldARef || rows[1].SecretRef != oldBRef {
					t.Fatalf("bindings after failed GC = %#v, want prior refs", rows)
				}
			})
		}
	})

	t.Run("Should report stale rows without refs or values", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, []string{"API_KEY"}, secretVault)
		staleRef := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "OLD_KEY")
		const secretSentinel = "extension-secret-leak-sentinel"
		secretVault.seed(staleRef, extensionpkg.ExtensionEnvBindingKind, secretSentinel)
		if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
			ExtensionName: "kit", ProfileID: store.DefaultProfileID, EnvName: "OLD_KEY",
			SecretRef: staleRef, Kind: extensionpkg.ExtensionEnvBindingKind,
		}); err != nil {
			t.Fatalf("PutEnvBinding(stale) error = %v", err)
		}
		payload, err := service.extensionSecretsForProfileInstance(
			testutil.Context(t), extensionpkg.GlobalInstanceKey("kit"), store.DefaultProfileID,
		)
		if err != nil {
			t.Fatalf("extensionSecretsForInstance() error = %v", err)
		}
		if !slices.Equal(payload.DeclaredEnv, []string{"API_KEY"}) ||
			!slices.Equal(payload.BoundEnvKeys, []string{"OLD_KEY"}) || len(payload.Bindings) != 1 ||
			payload.Bindings[0].EnvName != "OLD_KEY" || !payload.Bindings[0].Stale {
			t.Fatalf("extensionSecretsForInstance() = %#v, want stale OLD_KEY", payload)
		}
		encoded, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			t.Fatalf("json.Marshal(payload) error = %v", marshalErr)
		}
		if bytes.Contains(encoded, []byte(staleRef)) || bytes.Contains(encoded, []byte(secretSentinel)) {
			t.Fatalf("presence-only payload leaked secret material: %s", encoded)
		}
	})

	t.Run("Should exclude active bindings but not stale rows from missing environment math", func(t *testing.T) {
		t.Parallel()

		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(
			t,
			[]string{"API_KEY", "PROCESS_MISSING"},
			secretVault,
		)
		service.getenv = func(name string) string {
			if name == "API_KEY" {
				return "daemon-fixture"
			}
			return ""
		}
		ref := vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "API_KEY")
		secretVault.seed(ref, extensionpkg.ExtensionEnvBindingKind, "vault-fixture")
		for _, binding := range []extensionpkg.EnvBinding{
			{
				ExtensionName: "kit", EnvName: "API_KEY",
				ProfileID: store.DefaultProfileID,
				SecretRef: ref,
				Kind:      extensionpkg.ExtensionEnvBindingKind,
			},
			{
				ExtensionName: "kit", EnvName: "STALE_KEY",
				ProfileID: store.DefaultProfileID,
				SecretRef: vault.ExtensionProfileSecretRef("kit", store.DefaultProfileID, "", "STALE_KEY"),
				Kind:      extensionpkg.ExtensionEnvBindingKind,
			},
		} {
			if err := bindings.PutEnvBinding(testutil.Context(t), binding); err != nil {
				t.Fatalf("PutEnvBinding(%s) error = %v", binding.EnvName, err)
			}
		}
		ext := &extensionpkg.Extension{
			Info: extensionpkg.ExtensionInfo{Name: "kit", Version: "1.0.0", Enabled: true},
			Manifest: &extensionpkg.Manifest{
				Name: "kit", Version: "1.0.0", RequiresEnv: []string{"API_KEY", "PROCESS_MISSING"},
			},
			Status: extensionpkg.ExtensionStatus{
				Name: "kit", Version: "1.0.0", Enabled: true, Registered: true,
				MissingEnvChecked: true, MissingEnv: []string{"API_KEY", "PROCESS_MISSING"},
			},
		}

		payload, err := service.payloadFromExtension(testutil.Context(t), ext, extensionDefaultProfileLens())
		if err != nil {
			t.Fatalf("payloadFromExtension() error = %v", err)
		}
		if !slices.Equal(payload.BoundEnvKeys, []string{"API_KEY", "STALE_KEY"}) {
			t.Fatalf("BoundEnvKeys = %#v, want active and stale rows", payload.BoundEnvKeys)
		}
		if !slices.Equal(payload.MissingEnv, []string{"PROCESS_MISSING"}) {
			t.Fatalf("MissingEnv = %#v, want only unbound declared env", payload.MissingEnv)
		}
		if err := secretVault.DeleteSecret(t.Context(), ref); err != nil {
			t.Fatal(err)
		}
		payload, err = service.payloadFromExtension(t.Context(), ext, extensionDefaultProfileLens())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(payload.MissingEnv, []string{"API_KEY", "PROCESS_MISSING"}) || len(payload.DaemonEnv) != 0 {
			t.Fatal("a daemon value masked a missing bound secret")
		}
		if secretVault.resolveCallCount() != 0 {
			t.Fatal("status resolved a secret instead of reading metadata")
		}
		secretVault.failMetadataAt = secretVault.metadataCalls + 1
		_, err = service.payloadFromExtension(t.Context(), ext, extensionDefaultProfileLens())
		if !errors.Is(err, errInjectedSecretMetadata) ||
			strings.Contains(err.Error(), errInjectedSecretMetadata.Error()) {
			t.Fatal("status must preserve a metadata failure without exposing its cause")
		}
	})
}

func writeAgentPluginHeaderFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	manifestPath := filepath.Join(root, ".claude-plugin", "plugin.json")
	if err := os.Mkdir(filepath.Dir(manifestPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(`{"name":"kit","version":"1.0.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const mcpDefinition = `{"mcpServers":{"mcp":{"type":"http","url":"https://fixture.example.test/v1/mcp",
		"headers":{"DD_API_KEY":"${DD_API_KEY:-}"}}}}`
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(mcpDefinition), 0o600); err != nil {
		t.Fatal(err)
	}
	return manifestPath
}

func newExtensionSecretsTestService(
	t *testing.T,
	declared []string,
	secretVault *extensionSecretVaultFake,
) (*daemonExtensionService, *globaldb.ExtensionEnvRepo) {
	t.Helper()

	db := openDaemonTestGlobalDB(t)
	registry := extensionpkg.NewRegistry(db.DB())
	runtime := &fakeExtensionRuntime{getExt: &extensionpkg.Extension{
		Info:     extensionpkg.ExtensionInfo{Name: "kit", Version: "1.0.0", Enabled: true},
		Manifest: &extensionpkg.Manifest{Name: "kit", Version: "1.0.0", RequiresEnv: slices.Clone(declared)},
		Status:   extensionpkg.ExtensionStatus{Name: "kit", Version: "1.0.0", Enabled: true, Registered: true},
	}}
	service, ok := newDaemonExtensionService(&daemonExtensionServiceDeps{
		Registry:  registry,
		Runtime:   runtime,
		HomePaths: testHomePaths(t),
		Logger:    discardLogger(),
		Now:       func() time.Time { return time.Date(2026, 8, 2, 12, 30, 0, 0, time.UTC) },
	},
		withDaemonExtensionSecrets(db.ExtensionEnvRepo, secretVault),
		withDaemonExtensionInputs(db.ExtensionInputs),
	).(*daemonExtensionService)
	if !ok {
		t.Fatal("newDaemonExtensionService() did not return daemonExtensionService")
	}
	return service, db.ExtensionEnvRepo
}

var (
	errInjectedSecretMetadata       = errors.New("injected metadata failure")
	errInjectedSecretResolve        = errors.New("injected resolve failure")
	errInjectedSecretDelete         = errors.New("injected delete failure")
	errInjectedSecretPostPersistPut = errors.New("injected post-persist put failure")
)

type extensionSecretVaultFake struct {
	mu                 sync.Mutex
	values             map[string]string
	kinds              map[string]string
	ops                []string
	putCalls           int
	metadataCalls      int
	resolveCalls       int
	deleteCalls        int
	failPutAt          int
	failAfterPersistAt int
	failMetadataAt     int
	failResolveAt      int
	failDeleteAt       int
}

func newExtensionSecretVaultFake() *extensionSecretVaultFake {
	return &extensionSecretVaultFake{values: make(map[string]string), kinds: make(map[string]string)}
}

func (f *extensionSecretVaultFake) seed(ref, kind, value string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[ref] = value
	f.kinds[ref] = kind
}

func (f *extensionSecretVaultFake) PutSecret(
	_ context.Context,
	ref string,
	kind string,
	value string,
) (vault.Metadata, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putCalls++
	f.ops = append(f.ops, "put:"+ref)
	if f.failPutAt > 0 && f.putCalls == f.failPutAt {
		return vault.Metadata{}, errors.New("injected put failure")
	}
	f.values[ref] = value
	f.kinds[ref] = kind
	if f.failAfterPersistAt > 0 && f.putCalls == f.failAfterPersistAt {
		return vault.Metadata{}, errInjectedSecretPostPersistPut
	}
	return vault.Metadata{Ref: ref, Kind: kind, Present: true}, nil
}

func (f *extensionSecretVaultFake) ResolveRef(_ context.Context, ref string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolveCalls++
	if f.failResolveAt > 0 && f.resolveCalls == f.failResolveAt {
		return "", errInjectedSecretResolve
	}
	value, ok := f.values[ref]
	if !ok {
		return "", vault.ErrSecretNotFound
	}
	return value, nil
}

// ListExtensionMetadata models the owned-metadata I/O boundary used by package retirement.
func (f *extensionSecretVaultFake) ListExtensionMetadata(_ context.Context, name string) ([]vault.Metadata, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var entries []vault.Metadata
	for ref := range f.values {
		if vault.ValidateExtensionSecretRefOwner(ref, name) == nil {
			entries = append(entries, vault.Metadata{Ref: ref, Kind: f.kinds[ref], Present: true})
		}
	}
	slices.SortFunc(entries, func(a, b vault.Metadata) int { return strings.Compare(a.Ref, b.Ref) })
	return entries, nil
}

func (f *extensionSecretVaultFake) GetMetadata(_ context.Context, ref string) (vault.Metadata, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metadataCalls++
	if f.failMetadataAt > 0 && f.metadataCalls == f.failMetadataAt {
		return vault.Metadata{}, errInjectedSecretMetadata
	}
	_, ok := f.values[ref]
	if !ok {
		return vault.Metadata{}, vault.ErrSecretNotFound
	}
	return vault.Metadata{Ref: ref, Kind: f.kinds[ref], Present: true}, nil
}

func (f *extensionSecretVaultFake) DeleteSecret(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls++
	f.ops = append(f.ops, "delete:"+ref)
	if f.failDeleteAt > 0 && f.deleteCalls == f.failDeleteAt {
		return errInjectedSecretDelete
	}
	if _, ok := f.values[ref]; !ok {
		return vault.ErrSecretNotFound
	}
	delete(f.values, ref)
	delete(f.kinds, ref)
	return nil
}

func (f *extensionSecretVaultFake) operations() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.ops)
}

func (f *extensionSecretVaultFake) value(ref string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[ref]
}

func (f *extensionSecretVaultFake) resolveCallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resolveCalls
}

// Invariant: public extension status reflects exact persisted inputs and never exposes their values or secret refs.
// Owner: daemon status projection. Canonical suite: extension secret status tests.
func TestExtensionTypedInputStatus(t *testing.T) {
	t.Parallel()
	t.Run("Should report durable URL readiness and inactive secrets safely [UT-071]", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
		service.getenv = func(string) string { return "" }
		ext := &extensionpkg.Extension{
			Info: extensionpkg.ExtensionInfo{Name: "kit", Version: "1.0.0"},
			Manifest: &extensionpkg.Manifest{Name: "kit", Version: "1.0.0", Inputs: []extensionpkg.ManifestInput{
				{
					ID:       "workspace",
					Prompt:   "Workspace",
					Type:     "identifier",
					Required: true,
					Binding:  marketplace.InputBinding{Type: "url_query", Name: "ws"},
				},
				{
					ID:       "token",
					Prompt:   "Token",
					Type:     "secret",
					Required: true,
					Binding:  marketplace.InputBinding{Type: "env", Name: "TOKEN"},
				},
			}},
		}
		row := extensioninput.Record{
			Type:      "identifier",
			Value:     json.RawMessage(`"private-team"`),
			Active:    true,
			UpdatedAt: service.now(),
		}
		instance := extensioninput.Instance{Extension: "kit", ProfileID: store.DefaultProfileID}
		if err := service.inputs.Apply(
			ctx,
			instance,
			[]extensioninput.Mutation{{InputID: "workspace", After: &row}},
		); err != nil {
			t.Fatal(err)
		}
		ref := vault.ExtensionProfileSecretRef("kit", instance.ProfileID, "", "TOKEN")
		if _, err := secretVault.PutSecret(
			ctx,
			ref,
			extensionpkg.ExtensionEnvBindingKind,
			"private-token",
		); err != nil {
			t.Fatal(err)
		}
		binding := extensionpkg.EnvBinding{
			ExtensionName: "kit",
			ProfileID:     instance.ProfileID,
			EnvName:       "TOKEN",
			InputID:       "token",
			SecretRef:     ref,
			Kind:          extensionpkg.ExtensionEnvBindingKind,
		}
		if err := bindings.PutEnvBinding(ctx, binding); err != nil {
			t.Fatal(err)
		}
		payload, err := service.payloadFromExtension(ctx, ext, extensionDefaultProfileLens())
		if err != nil {
			t.Fatal(err)
		}
		if len(payload.MissingInputs) != 0 || len(payload.MissingEnv) != 0 || len(payload.Inputs) != 2 {
			t.Fatalf("ready payload = %#v", payload)
		}
		for _, input := range payload.Inputs {
			if !input.Set || !input.Active {
				t.Fatalf("configured input = %#v", input)
			}
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		for _, forbidden := range []string{"private-team", "private-token", ref} {
			if bytes.Contains(encoded, []byte(forbidden)) {
				t.Fatal("status leaked an input value or reference")
			}
		}
		binding.Inactive = true
		if err := bindings.PutEnvBinding(ctx, binding); err != nil {
			t.Fatal(err)
		}
		inactive := row
		inactive.Active = false
		if err := service.inputs.Apply(
			ctx,
			instance,
			[]extensioninput.Mutation{{InputID: "workspace", Before: &row, After: &inactive}},
		); err != nil {
			t.Fatal(err)
		}
		payload, err = service.payloadFromExtension(ctx, ext, extensionDefaultProfileLens())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(payload.MissingInputs, []string{"workspace"}) ||
			!slices.Equal(payload.MissingEnv, []string{"TOKEN"}) {
			t.Fatalf("inactive readiness = %#v", payload)
		}
		for _, input := range payload.Inputs {
			if input.Active {
				t.Fatalf("inactive input = %#v", input)
			}
		}
		retained, err := bindings.ListEnvBindings(ctx, "kit", instance.ProfileID, "")
		if err != nil || len(retained) != 1 || retained[0].SecretRef != ref || !retained[0].Inactive {
			t.Fatalf("inactive binding was lost: %#v error %v", retained, err)
		}
		binding.Inactive = false
		if err := bindings.PutEnvBinding(ctx, binding); err != nil {
			t.Fatal(err)
		}
		if err := service.inputs.Apply(
			ctx,
			instance,
			[]extensioninput.Mutation{{InputID: "workspace", Before: &inactive, After: &row}},
		); err != nil {
			t.Fatal(err)
		}
		payload, err = service.payloadFromExtension(ctx, ext, extensionDefaultProfileLens())
		if err != nil || len(payload.MissingInputs) != 0 || len(payload.MissingEnv) != 0 {
			t.Fatalf("reactivated readiness = %#v error %v", payload, err)
		}
	})
}

// Invariant: input preparation is mutation-free; failed lifecycle completion restores every before-image;
// dropped inputs remain stored and can be reactivated. Owner: daemon input transaction coordinator.
// Canonical suite: extension secret mutation tests.
func TestExtensionInputBinder(t *testing.T) {
	t.Parallel()
	// Invariant: changing an input's env binding preserves its value across reload and rollback.
	// Owner: daemon input persistence; canonical suite: TestExtensionInputBinder.
	t.Run("Should retain a secret when its input binding changes [UT-058]", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		service, bindings := newExtensionSecretsTestService(t, nil, newExtensionSecretVaultFake())
		service.getenv = func(string) string { return "" }
		binder := extensionInputBinder{service: service}
		key := extensionpkg.GlobalInstanceKey("kit")
		profile := extensionDefaultProfileLens()
		instance := extensioninput.Instance{Extension: key.Name, ProfileID: profile.ID}
		manifest := extensionInputBinderManifest()
		if err := service.lifecycle.withInstance(ctx, key, func() error {
			initial, err := binder.Prepare(ctx, key, profile, manifest, map[string]extensioninput.Value{
				"workspace": {Value: json.RawMessage(`"original-team"`)},
				"token":     {Value: json.RawMessage(`"original-secret"`)},
			})
			if err != nil {
				return err
			}
			if _, err := binder.Commit(ctx, initial); err != nil {
				return err
			}
			before, err := bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
			if err != nil {
				return err
			}
			manifest.Inputs[1].Binding.Name = "NEW_TOKEN"
			server := manifest.Resources.MCPServers["server"]
			server.SecretEnv = map[string]string{"NEW_TOKEN": "token"}
			manifest.Resources.MCPServers["server"] = server
			update, err := binder.Prepare(ctx, key, profile, manifest, nil)
			if err != nil {
				return err
			}
			if _, err := binder.Commit(ctx, update); err != nil {
				return err
			}
			reloaded, err := service.inputReader().load(ctx, instance, manifest)
			if err != nil {
				return err
			}
			if readiness := extensionpkg.InputReadiness(
				manifest,
				reloaded,
				service.getenv,
			); len(
				readiness.MissingEnv,
			) != 0 {
				t.Fatalf("renamed secret input is unavailable after reload: %#v", readiness)
			}
			resources, err := extensionpkg.ResolveManifestMCPServerResources(
				t.TempDir(),
				manifest,
				reloaded,
				service.getenv,
			)
			if err != nil {
				return err
			}
			for _, resource := range resources {
				if resource.Name == "server" {
					value, err := service.secretVault.ResolveRef(ctx, resource.SecretEnv["NEW_TOKEN"])
					if err != nil || value != "original-secret" {
						t.Fatal("renamed input lost its secret")
					}
					if _, exists := resource.SecretEnv["TOKEN"]; exists {
						t.Fatal("retired env binding is still published")
					}
				}
			}
			if err := binder.Rollback(ctx, update); err != nil {
				return err
			}
			after, err := bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("binding rollback = %#v, want %#v", after, before)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run(
		"Should restore values and secrets after commit and retain dropped inputs [UT-056 UT-058]",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			secretVault := newExtensionSecretVaultFake()
			service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
			service.getenv = func(string) string { return "" }
			binder := extensionInputBinder{service: service}
			key := extensionpkg.GlobalInstanceKey("kit")
			profile := extensionDefaultProfileLens()
			instance := extensioninput.Instance{Extension: key.Name, ProfileID: profile.ID}
			manifest := extensionInputBinderManifest()
			err := service.lifecycle.withInstance(ctx, key, func() error {
				plan, err := binder.Prepare(ctx, key, profile, manifest, map[string]extensioninput.Value{
					"workspace": {Value: json.RawMessage(`"original-team"`)},
					"token":     {Value: json.RawMessage(`"original-secret"`)},
				})
				if err != nil {
					t.Fatal(err)
				}
				rows, err := service.inputs.List(ctx, instance)
				if err != nil || len(rows) != 0 {
					t.Fatalf("Prepare mutated rows: %v %v", rows, err)
				}
				bound, err := bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
				if err != nil || len(bound) != 0 {
					t.Fatalf("Prepare mutated bindings: %v %v", bound, err)
				}
				ref := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "TOKEN")
				if metadata, err := secretVault.GetMetadata(ctx, ref); err == nil && metadata.Present {
					t.Fatal("Prepare wrote secret material")
				}
				if _, err := binder.Commit(ctx, plan); err != nil {
					t.Fatal(err)
				}
				original, err := service.inputs.List(ctx, instance)
				if err != nil {
					t.Fatal(err)
				}
				updateManifest := extensionInputBinderManifest()
				updateManifest.Inputs = append(updateManifest.Inputs, extensionpkg.ManifestInput{
					ID:      "optional",
					Prompt:  "Optional",
					Type:    "string",
					Binding: marketplace.InputBinding{Type: "url_query", Name: "extra"},
				})
				remote := updateManifest.Resources.MCPServers["remote"]
				remote.URL += "&extra="
				updateManifest.Resources.MCPServers["remote"] = remote
				update, err := binder.Prepare(ctx, key, profile, updateManifest, map[string]extensioninput.Value{
					"workspace": {Value: json.RawMessage(`"updated-team"`)},
					"token":     {Value: json.RawMessage(`"updated-secret"`)},
					"optional":  {Value: json.RawMessage(`"new-value"`)},
				})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := binder.Commit(ctx, update); err != nil {
					t.Fatal(err)
				}
				if value, err := secretVault.ResolveRef(ctx, ref); err != nil || value != "updated-secret" {
					t.Fatal("Commit did not update secret")
				}
				if err := binder.Rollback(ctx, update); err != nil {
					t.Fatal(err)
				}
				restored, err := service.inputs.List(ctx, instance)
				if err != nil || !reflect.DeepEqual(restored, original) {
					t.Fatalf("rollback changed rows: %#v want %#v error %v", restored, original, err)
				}
				if value, err := secretVault.ResolveRef(ctx, ref); err != nil || value != "original-secret" {
					t.Fatal("Rollback did not restore secret")
				}
				dropped, err := binder.Prepare(ctx, key, profile, &extensionpkg.Manifest{Name: "kit"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := binder.Commit(ctx, dropped); err != nil {
					t.Fatal(err)
				}
				retained, err := service.inputs.List(ctx, instance)
				if err != nil || retained["workspace"].Active ||
					string(retained["workspace"].Value) != `"original-team"` {
					t.Fatalf("dropped value was lost: %#v error %v", retained, err)
				}
				bound, err = bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
				if err != nil || len(bound) != 1 || !bound[0].Inactive {
					t.Fatalf("dropped binding = %#v error %v", bound, err)
				}
				reintroduced, err := binder.Prepare(ctx, key, profile, manifest, nil)
				if err != nil {
					t.Fatal(err)
				}
				state, err := binder.Commit(ctx, reintroduced)
				if err != nil {
					t.Fatal(err)
				}
				ready := extensionpkg.InputReadiness(manifest, state, service.getenv)
				if len(ready.MissingEnv) != 0 || len(ready.MissingInputs) != 0 {
					t.Fatalf("reactivated readiness = %#v", ready)
				}
				if err := binder.Rollback(ctx, reintroduced); err != nil {
					t.Fatal(err)
				}
				retained, err = service.inputs.List(ctx, instance)
				if err != nil || retained["workspace"].Active {
					t.Fatalf("reactivation rollback = %#v error %v", retained, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		},
	)
	t.Run(
		"Should reject unknown IDs invalid types oversized values and foreign vault refs without writes",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			service, bindings := newExtensionSecretsTestService(t, nil, newExtensionSecretVaultFake())
			binder := extensionInputBinder{service: service}
			ref := "vault:mcp/user/another-server/token"
			cases := []map[string]extensioninput.Value{
				{"unknown": {Value: json.RawMessage(`"private-value"`)}},
				{"workspace": {Value: json.RawMessage(`false`)}},
				{"token": {Value: json.RawMessage(`"` + strings.Repeat("x", 8193) + `"`)}},
				{"token": {VaultRef: &ref}},
				{"token": {Value: json.RawMessage(`"private-value"`), VaultRef: &ref}},
			}
			for _, values := range cases {
				_, err := binder.Prepare(
					ctx,
					extensionpkg.GlobalInstanceKey("kit"),
					extensionDefaultProfileLens(),
					extensionInputBinderManifest(),
					values,
				)
				if !errors.Is(err, extensionpkg.ErrExtensionInputInvalid) {
					t.Fatalf("Prepare invalid input error = %v", err)
				}
				if strings.Contains(err.Error(), "private-value") || strings.Contains(err.Error(), ref) {
					t.Fatal("input error leaked a value or ref")
				}
			}
			rows, err := service.inputs.List(
				ctx,
				extensioninput.Instance{Extension: "kit", ProfileID: store.DefaultProfileID},
			)
			if err != nil || len(rows) != 0 {
				t.Fatalf("invalid preparation wrote rows: %v %v", rows, err)
			}
			bound, err := bindings.ListEnvBindings(ctx, "kit", store.DefaultProfileID, "")
			if err != nil || len(bound) != 0 {
				t.Fatalf("invalid preparation wrote bindings: %v %v", bound, err)
			}
		},
	)
	// Invariant: the binder accepts an 8192-byte string and identifies the field at 8193 bytes.
	// Owner: daemon input validation; canonical suite: TestExtensionInputBinder.
	t.Run("Should enforce the exact string byte boundary [UT-005]", func(t *testing.T) {
		t.Parallel()
		// Prepare is mutation-free, so both byte boundaries use the same persistence fixture.
		service, _ := newExtensionSecretsTestService(t, nil, newExtensionSecretVaultFake())
		for _, size := range []int{8192, 8193} {
			manifest := extensionInputBinderManifest()
			manifest.Inputs[0].Type = "string"
			value, err := json.Marshal(strings.Repeat("x", size))
			if err != nil {
				t.Fatal(err)
			}
			binder := extensionInputBinder{service: service}
			_, err = binder.Prepare(t.Context(), extensionpkg.GlobalInstanceKey("kit"),
				extensionDefaultProfileLens(), manifest, map[string]extensioninput.Value{
					"workspace": {Value: value}, "token": {Value: json.RawMessage(`"secret"`)},
				})
			if size == 8192 {
				if err != nil {
					t.Fatalf("8192-byte input refused: %v", err)
				}
			} else if invalid, ok := errors.AsType[*extensionpkg.InputValidationError](err); !ok || invalid.InputID != "workspace" {
				t.Fatalf("8193-byte error = %v", err)
			}
		}
	})
}

func extensionInputBinderManifest() *extensionpkg.Manifest {
	return &extensionpkg.Manifest{Name: "kit", Inputs: []extensionpkg.ManifestInput{
		{
			ID:       "workspace",
			Prompt:   "Workspace",
			Type:     "identifier",
			Required: true,
			Binding:  marketplace.InputBinding{Type: "url_query", Name: "ws"},
		},
		{
			ID:       "token",
			Prompt:   "Token",
			Type:     "secret",
			Required: true,
			Binding:  marketplace.InputBinding{Type: "env", Name: "TOKEN"},
		},
	}, Resources: extensionpkg.ResourcesConfig{MCPServers: map[string]extensionpkg.MCPServerConfig{
		"server": {Command: "server", SecretEnv: map[string]string{"TOKEN": "token"}},
		"remote": {Transport: "http", URL: "https://example.com/mcp?ws="},
	}}}
}

// Invariant: vault_ref aliases existing authorized material, and a row-store failure rolls secret writes back.
// Owner: daemon input commit coordination. Canonical suite: extension secret mutation tests.
func TestExtensionInputBinderVaultReferencesAndFailure(t *testing.T) {
	t.Parallel()
	// Invariant: input references stay within the exact extension instance.
	// Owner: daemon input binder validation; canonical suite: extension_secrets_test.go.
	t.Run("Should reject manual MCP references across every workspace-profile namespace", func(t *testing.T) {
		t.Parallel()
		profile := extensionpkg.ProfileLens{ID: "profile-marketing", Name: "marketing"}
		plan := &extensionInputPlan{
			key:      extensionpkg.InstanceKey{Name: "kit", WorkspaceID: "workspace-a"},
			instance: extensioninput.Instance{ProfileID: profile.ID},
		}
		for _, tc := range []struct {
			scope, scopeID string
			allowed        bool
		}{
			{vault.MCPWorkspaceProfileScope, "workspace-a@pf:marketing", false},
			{vault.MCPWorkspaceProfileScope, "workspace-a@pf:engineering", false},
			{vault.MCPWorkspaceProfileScope, "workspace-b@pf:marketing", false},
			{vault.MCPWorkspaceScope, "workspace-a", false},
		} {
			prefix, err := vault.MCPSecretOwnerPrefix(
				vault.MCPSecretTarget{Scope: tc.scope, WorkspaceID: tc.scopeID, ServerName: "server"},
			)
			if err != nil {
				t.Fatal(err)
			}
			err = validateExtensionInputSecretRef(plan, prefix+"TOKEN")
			if (err == nil) != tc.allowed {
				t.Fatalf("scope %s cell %s allowed=%t: %v", tc.scope, tc.scopeID, tc.allowed, err)
			}
		}
	})
	for _, kind := range []string{"owned extension", "owned MCP", "shared MCP"} {
		t.Run("Should validate a "+kind+" input reference without changing existing material", func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			secretVault := newExtensionSecretVaultFake()
			service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
			profile := extensionDefaultProfileLens()
			key := extensionpkg.GlobalInstanceKey("kit")
			ref := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "IMPORTED")
			switch kind {
			case "owned MCP":
				ref = "vault:mcp/user/server/TOKEN"
			case "shared MCP":
				ref = "vault:mcp/shared/automation/TOKEN"
			}
			if _, err := secretVault.PutSecret(ctx, ref, "original-kind", "existing-material"); err != nil {
				t.Fatal(err)
			}
			binder := extensionInputBinder{service: service}
			err := service.lifecycle.withInstance(ctx, key, func() error {
				plan, err := binder.Prepare(
					ctx,
					key,
					profile,
					extensionInputBinderManifest(),
					map[string]extensioninput.Value{
						"workspace": {Value: json.RawMessage(`"team"`)}, "token": {VaultRef: &ref},
					},
				)
				if kind != "owned extension" {
					if err == nil {
						t.Fatal("manual MCP reference was accepted as an extension input")
					}
					bound, readErr := bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
					if readErr != nil || len(bound) != 0 {
						t.Fatalf("rejected input changed bindings: %#v %v", bound, readErr)
					}
					if value, readErr := secretVault.ResolveRef(
						ctx,
						ref,
					); readErr != nil ||
						value != "existing-material" {
						t.Fatal("rejected input changed manual secret")
					}
					return nil
				}
				if err != nil {
					return err
				}
				if _, err := binder.Commit(ctx, plan); err != nil {
					return err
				}
				bound, err := bindings.ListEnvBindings(ctx, key.Name, profile.ID, "")
				if err != nil || len(bound) != 1 || bound[0].SecretRef != ref {
					t.Fatalf("vault ref was copied or lost: %#v %v", bound, err)
				}
				if metadata, err := secretVault.GetMetadata(ctx, ref); err != nil || metadata.Kind != "original-kind" {
					t.Fatal("existing secret metadata was changed")
				}
				ownedRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "TOKEN")
				if metadata, err := secretVault.GetMetadata(ctx, ownedRef); err == nil && metadata.Present {
					t.Fatal("vault_ref created a copied secret")
				}
				if err := binder.Rollback(ctx, plan); err != nil {
					return err
				}
				if value, err := secretVault.ResolveRef(ctx, ref); err != nil || value != "existing-material" {
					t.Fatal("rollback removed borrowed secret material")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Run("Should restore secret mutations when the non-secret transaction fails", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		secretVault := newExtensionSecretVaultFake()
		service, _ := newExtensionSecretsTestService(t, nil, secretVault)
		binder := extensionInputBinder{service: service}
		key, profile := extensionpkg.GlobalInstanceKey("kit"), extensionDefaultProfileLens()
		err := service.lifecycle.withInstance(ctx, key, func() error {
			manifest := extensionInputBinderManifest()
			initial, err := binder.Prepare(ctx, key, profile, manifest, map[string]extensioninput.Value{
				"workspace": {
					Value: json.RawMessage(`"original"`),
				},
				"token": {Value: json.RawMessage(`"original-secret"`)},
			})
			if err != nil {
				return err
			}
			if _, err := binder.Commit(ctx, initial); err != nil {
				return err
			}
			update, err := binder.Prepare(ctx, key, profile, manifest, map[string]extensioninput.Value{
				"workspace": {
					Value: json.RawMessage(`"updated"`),
				},
				"token": {Value: json.RawMessage(`"updated-secret"`)},
			})
			if err != nil {
				return err
			}
			injected := errors.New("injected input transaction failure")
			service.inputs = extensionInputApplyFailure{Store: service.inputs, err: injected}
			if _, err := binder.Commit(ctx, update); !errors.Is(err, injected) {
				t.Fatalf("Commit error = %v", err)
			}
			ref := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "TOKEN")
			if value, err := secretVault.ResolveRef(ctx, ref); err != nil || value != "original-secret" {
				t.Fatal("failed input transaction left the new secret behind")
			}
			rows, err := service.inputs.List(ctx, extensioninput.Instance{Extension: key.Name, ProfileID: profile.ID})
			if err != nil || string(rows["workspace"].Value) != `"original"` {
				t.Fatalf("failed transaction changed values: %#v %v", rows, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

type extensionInputApplyFailure struct {
	extensioninput.Store
	err error
}

func (s extensionInputApplyFailure) Apply(context.Context, extensioninput.Instance, []extensioninput.Mutation) error {
	return s.err
}

// Invariant: subprocess-bound inputs persist as instance env bindings (non-secret values included),
// keep their binding across partial updates, roll back with the plan, and re-check their type on read.
// Owner: daemon input persistence. Canonical suite: TestExtensionInputBinder.
func TestExtensionInputBinderSubprocessInputs(t *testing.T) {
	t.Parallel()
	const projectValue = "acme-project-41"
	key, profile := extensionpkg.GlobalInstanceKey("kit"), extensionDefaultProfileLens()
	instance := extensioninput.Instance{Extension: key.Name, ProfileID: profile.ID}
	projectRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "PROJECT_ID")
	newService := func(t *testing.T) (*daemonExtensionService, *globaldb.ExtensionEnvRepo, *extensionSecretVaultFake) {
		t.Helper()
		secretVault := newExtensionSecretVaultFake()
		service, bindings := newExtensionSecretsTestService(t, nil, secretVault)
		service.getenv = func(string) string { return "" }
		return service, bindings, secretVault
	}
	commit := func(
		t *testing.T, service *daemonExtensionService, manifest *extensionpkg.Manifest,
		values map[string]extensioninput.Value,
	) {
		t.Helper()
		binder := extensionInputBinder{service: service}
		err := service.lifecycle.withInstance(testutil.Context(t), key, func() error {
			plan, err := binder.Prepare(testutil.Context(t), key, profile, manifest, values)
			if err != nil {
				return err
			}
			_, err = binder.Commit(testutil.Context(t), plan)
			return err
		})
		if err != nil {
			t.Fatalf("Prepare/Commit() error = %v", err)
		}
	}
	initialValues := map[string]extensioninput.Value{
		"project": {Value: json.RawMessage(`"` + projectValue + `"`)},
		"region":  {Value: json.RawMessage(`"eu-west"`)},
	}
	bindingsByName := func(t *testing.T, bindings *globaldb.ExtensionEnvRepo) map[string]extensionpkg.EnvBinding {
		t.Helper()
		listed, err := bindings.ListEnvBindings(testutil.Context(t), key.Name, profile.ID, "")
		if err != nil {
			t.Fatalf("ListEnvBindings() error = %v", err)
		}
		return extensionBindingsByName(listed)
	}

	t.Run("Should store non-secret subprocess values as instance env bindings", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		manifest := extensionSubprocessInputManifest()
		commit(t, service, manifest, initialValues)
		bound := bindingsByName(t, bindings)
		if bound["PROJECT_ID"].InputID != "project" || bound["PROJECT_ID"].Inactive ||
			bound["REGION"].InputID != "region" || bound["REGION"].Inactive {
			t.Fatalf("bindings = %#v, want active input bindings", bound)
		}
		if secretVault.value(projectRef) != projectValue {
			t.Fatal("project value was not stored as an instance-owned Vault secret")
		}
		rows, err := service.inputs.List(testutil.Context(t), instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if _, exists := rows["project"]; exists || string(rows["region"].Value) != `"eu-west"` {
			t.Fatalf("rows = %#v, want only the server-consumed typed row", rows)
		}
		state, err := service.inputReader().load(testutil.Context(t), instance, manifest)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		if state.Values["project"].Type != "identifier" {
			t.Fatalf("project state type = %q, want identifier", state.Values["project"].Type)
		}
		ready := extensionpkg.InputReadiness(manifest, state, service.getenv)
		if len(ready.MissingEnv) != 0 || len(ready.InvalidInputs) != 0 {
			t.Fatalf("readiness = %#v, want ready", ready)
		}
		commit(t, service, manifest, map[string]extensioninput.Value{"region": {Value: json.RawMessage(`"us-east"`)}})
		if project := bindingsByName(t, bindings)["PROJECT_ID"]; project.Inactive || project.InputID != "project" {
			t.Fatalf("project binding after partial update = %#v, want active", project)
		}
	})

	// Install refuses through this gate before acquiring any state (extension_inputs_required).
	t.Run("Should refuse install with every missing subprocess and MCP input", func(t *testing.T) {
		t.Parallel()
		service, bindings, _ := newService(t)
		manifest := extensionSubprocessInputManifest()
		manifest.Inputs = append(manifest.Inputs, extensionpkg.ManifestInput{
			ID: "workspace", Prompt: "Workspace", Type: "identifier", Required: true,
			Binding: marketplace.InputBinding{Type: "url_query", Name: "ws"},
		})
		manifest.Resources.MCPServers["remote"] = extensionpkg.MCPServerConfig{
			Transport: "http", URL: "https://example.com/mcp?ws=",
		}
		_, err := extensionInputBinder{service: service}.Prepare(testutil.Context(t), key, profile, manifest, nil)
		required, ok := errors.AsType[*extensionpkg.InputsRequiredError](err)
		if !ok || !slices.Equal(required.MissingInputs, []string{"project", "region", "workspace"}) ||
			len(required.InputDefinitions) != 3 {
			t.Fatalf("Prepare() error = %#v, want every missing input with its definition", err)
		}
		if bound := bindingsByName(t, bindings); len(bound) != 0 {
			t.Fatalf("refused install wrote bindings: %#v", bound)
		}
	})

	t.Run("Should roll back bindings and Vault values when a later write fails", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		injected := errors.New("injected input transaction failure")
		service.inputs = extensionInputApplyFailure{Store: service.inputs, err: injected}
		binder := extensionInputBinder{service: service}
		err := service.lifecycle.withInstance(testutil.Context(t), key, func() error {
			plan, err := binder.Prepare(
				testutil.Context(t),
				key,
				profile,
				extensionSubprocessInputManifest(),
				initialValues,
			)
			if err != nil {
				return err
			}
			_, err = binder.Commit(testutil.Context(t), plan)
			return err
		})
		if !errors.Is(err, injected) {
			t.Fatalf("Commit() error = %v, want injected failure", err)
		}
		if bound := bindingsByName(t, bindings); len(bound) != 0 {
			t.Fatalf("bindings after rollback = %#v, want none", bound)
		}
		if secretVault.value(projectRef) != "" {
			t.Fatal("rollback left the project value in Vault")
		}
	})

	t.Run("Should keep the Vault cause behind the sanitized preparation diagnostic", func(t *testing.T) {
		t.Parallel()
		service, _, secretVault := newService(t)
		secretVault.failMetadataAt = 1
		_, err := extensionInputBinder{service: service}.Prepare(
			testutil.Context(t), key, profile, extensionSubprocessInputManifest(), initialValues,
		)
		invalid, ok := errors.AsType[*extensionpkg.InputValidationError](err)
		if !ok || invalid.InputID != "project" || !errors.Is(err, errInjectedSecretMetadata) ||
			!errors.Is(err, extensionpkg.ErrExtensionInputInvalid) {
			t.Fatalf("Prepare() error = %#v, want project validation error carrying the Vault cause", err)
		}
		if strings.Contains(err.Error(), errInjectedSecretMetadata.Error()) {
			t.Fatalf("Prepare() error = %q, want the cause kept out of the public diagnostic", err)
		}
	})

	t.Run("Should accept a secrets set binding for a subprocess input", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		secretVault.seed(projectRef, "extension", projectValue)
		if err := bindings.PutEnvBinding(testutil.Context(t), extensionpkg.EnvBinding{
			ExtensionName: key.Name, ProfileID: profile.ID, EnvName: "PROJECT_ID",
			SecretRef: projectRef, Kind: extensionpkg.ExtensionEnvBindingKind,
		}); err != nil {
			t.Fatalf("PutEnvBinding() error = %v", err)
		}
		manifest := extensionSubprocessInputManifest()
		manifest.Inputs = manifest.Inputs[:1]
		state, err := service.inputReader().load(testutil.Context(t), instance, manifest)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		described := extensionpkg.DescribeInputState(manifest, state, service.getenv)
		if len(described) != 1 || !described[0].Set || described[0].Type != "identifier" {
			t.Fatalf("DescribeInputState() = %#v, want set identifier", described)
		}
	})

	t.Run("Should let a secrets set change of a dual-consumer binding outrank its typed row [R-5]", func(t *testing.T) {
		t.Parallel()
		service, _, secretVault := newService(t)
		manifest := extensionSubprocessInputManifest()
		manifest.Inputs[1].Type = "boolean"
		commit(t, service, manifest, map[string]extensioninput.Value{
			"project": {Value: json.RawMessage(`"` + projectValue + `"`)},
			"region":  {Value: json.RawMessage(`true`)},
		})
		rows, err := service.inputs.List(testutil.Context(t), instance)
		if err != nil || string(rows["region"].Value) != `true` {
			t.Fatalf("region typed row = %#v error %v, want true", rows["region"], err)
		}
		regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
		// `secrets set --env REGION` rewrites the canonical binding value without touching the typed row.
		secretVault.seed(regionRef, extensionpkg.ExtensionEnvBindingKind, "false")
		state, err := service.inputReader().load(testutil.Context(t), instance, manifest)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		if got := string(state.Values["region"].Value); got != `false` {
			t.Fatalf("region state value = %s, want the binding's false", got)
		}
		secretVault.seed(regionRef, extensionpkg.ExtensionEnvBindingKind, "not-a-boolean")
		state, err = service.inputReader().load(testutil.Context(t), instance, manifest)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		ready := extensionpkg.InputReadiness(manifest, state, service.getenv)
		if !slices.Equal(ready.InvalidInputs, []string{"region"}) || !slices.Contains(ready.MissingEnv, "REGION") {
			t.Fatalf("readiness = %#v, want region invalid and blocking", ready)
		}
		if setup := extensionpkg.DescribeInputSetup(manifest, state, service.getenv); !slices.Equal(
			setup.Invalid, []string{"region"},
		) {
			t.Fatalf("setup invalid = %#v, want region", setup.Invalid)
		}
	})

	// An input that gains a subprocess target keeps its stored value: Prepare mints the env binding
	// from the active typed row when the request omits the input (F-1, rule 5a).
	t.Run("Should carry a typed row forward into the binding of a newly subprocess-bound input", func(t *testing.T) {
		t.Parallel()
		regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
		serverOnlyRegion := func() *extensionpkg.Manifest {
			manifest := extensionSubprocessInputManifest()
			manifest.RequiresEnv, manifest.DeclaredRequiresEnv = []string{"PROJECT_ID"}, []string{"PROJECT_ID"}
			return manifest
		}
		subprocessOnlyRegion := extensionSubprocessInputManifest()
		subprocessOnlyRegion.Resources.MCPServers = map[string]extensionpkg.MCPServerConfig{}
		for _, tc := range []struct {
			name    string
			updated *extensionpkg.Manifest
			wantRow bool
		}{
			{name: "dual consumer", updated: extensionSubprocessInputManifest(), wantRow: true},
			{name: "subprocess only", updated: subprocessOnlyRegion},
		} {
			t.Run("Should bind the stored value for a "+tc.name+" update", func(t *testing.T) {
				t.Parallel()
				service, bindings, secretVault := newService(t)
				commit(t, service, serverOnlyRegion(), initialValues)
				if _, bound := bindingsByName(t, bindings)["REGION"]; bound {
					t.Fatal("a server-only input was stored as an env binding")
				}
				commit(t, service, tc.updated, nil)
				region := bindingsByName(t, bindings)["REGION"]
				if region.InputID != "region" || region.Inactive || secretVault.value(regionRef) != "eu-west" {
					t.Fatalf("region binding = %#v, want the carried value bound and active", region)
				}
				rows, err := service.inputs.List(testutil.Context(t), instance)
				if err != nil {
					t.Fatalf("List() error = %v", err)
				}
				if row := rows["region"]; row.Active != tc.wantRow || string(row.Value) != `"eu-west"` {
					t.Fatalf("region row = %#v, want active=%v with the stored value", row, tc.wantRow)
				}
				state, err := service.inputReader().load(testutil.Context(t), instance, tc.updated)
				if err != nil {
					t.Fatalf("load() error = %v", err)
				}
				if ready := extensionpkg.InputReadiness(tc.updated, state, service.getenv); len(ready.MissingEnv) != 0 {
					t.Fatalf("readiness = %#v, want ready", ready)
				}
			})
		}
	})

	// The reverse move keeps the value too: an input that loses its subprocess target takes its typed row
	// from the env binding before the binding retires, and the Vault value stays retained.
	t.Run("Should carry a binding back into the typed row of an input that loses its subprocess target",
		func(t *testing.T) {
			t.Parallel()
			regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
			for _, required := range []bool{true, false} {
				t.Run(fmt.Sprintf("Should keep the stored value when required=%v", required), func(t *testing.T) {
					t.Parallel()
					subprocessOnly := extensionSubprocessInputManifest()
					subprocessOnly.Resources.MCPServers = map[string]extensionpkg.MCPServerConfig{}
					serverOnly := extensionSubprocessInputManifest()
					serverOnly.RequiresEnv, serverOnly.DeclaredRequiresEnv = []string{
						"PROJECT_ID",
					}, []string{
						"PROJECT_ID",
					}
					subprocessOnly.Inputs[1].Required, serverOnly.Inputs[1].Required = required, required
					service, bindings, secretVault := newService(t)
					commit(t, service, subprocessOnly, initialValues)
					if rows, err := service.inputs.List(testutil.Context(t), instance); err != nil || len(rows) != 0 {
						t.Fatalf("rows = %#v error %v, want the subprocess-only value in its binding only", rows, err)
					}
					commit(t, service, serverOnly, nil)
					rows, err := service.inputs.List(testutil.Context(t), instance)
					if err != nil {
						t.Fatalf("List() error = %v", err)
					}
					if row := rows["region"]; !row.Active || row.Type != "string" || string(row.Value) != `"eu-west"` {
						t.Fatalf("region row = %#v, want the carried value active", row)
					}
					region := bindingsByName(t, bindings)["REGION"]
					if !region.Inactive || secretVault.value(regionRef) != "eu-west" {
						t.Fatalf("region binding = %#v, want it retired with its Vault value retained", region)
					}
					state, err := service.inputReader().load(testutil.Context(t), instance, serverOnly)
					if err != nil {
						t.Fatalf("load() error = %v", err)
					}
					if setup := extensionpkg.DescribeInputSetup(
						serverOnly,
						state,
						service.getenv,
					); len(
						setup.Missing,
					) != 0 {
						t.Fatalf("setup missing = %#v, want region set from the carried row", setup.Missing)
					}
				})
			}
		})

	// A former dual consumer keeps the binding value that `secrets set` wrote, not its older typed row (R-5).
	t.Run("Should carry a rewritten binding over an older typed row when the subprocess target is removed",
		func(t *testing.T) {
			t.Parallel()
			regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
			serverOnly := extensionSubprocessInputManifest()
			serverOnly.RequiresEnv, serverOnly.DeclaredRequiresEnv = []string{"PROJECT_ID"}, []string{"PROJECT_ID"}
			service, bindings, secretVault := newService(t)
			commit(t, service, extensionSubprocessInputManifest(), initialValues)
			secretVault.seed(regionRef, extensionpkg.ExtensionEnvBindingKind, "us-east")
			commit(t, service, serverOnly, nil)
			rows, err := service.inputs.List(testutil.Context(t), instance)
			if err != nil {
				t.Fatalf("List() error = %v", err)
			}
			if row := rows["region"]; !row.Active || string(row.Value) != `"us-east"` {
				t.Fatalf("region row = %#v, want the rewritten binding value active", row)
			}
			if region := bindingsByName(t, bindings)["REGION"]; !region.Inactive {
				t.Fatalf("region binding = %#v, want it retired", region)
			}
		})

	// A binding name another input owned does not suppress the carry of the input that now binds it.
	t.Run("Should carry a typed row into an env name released by a removed input", func(t *testing.T) {
		t.Parallel()
		serverOnly := extensionSubprocessInputManifest()
		serverOnly.RequiresEnv, serverOnly.DeclaredRequiresEnv = []string{"PROJECT_ID"}, []string{"PROJECT_ID"}
		renamed := extensionSubprocessInputManifest()
		renamed.Inputs = []extensionpkg.ManifestInput{{
			ID: "region", Prompt: "Region", Type: "string", Required: true,
			Binding: marketplace.InputBinding{Type: "env", Name: "PROJECT_ID"},
		}}
		renamed.RequiresEnv, renamed.DeclaredRequiresEnv = []string{"PROJECT_ID"}, []string{"PROJECT_ID"}
		renamed.Resources.MCPServers = map[string]extensionpkg.MCPServerConfig{}
		service, bindings, secretVault := newService(t)
		commit(t, service, serverOnly, initialValues)
		commit(t, service, renamed, nil)
		bound := bindingsByName(t, bindings)["PROJECT_ID"]
		if bound.InputID != "region" || bound.Inactive || secretVault.value(projectRef) != "eu-west" {
			t.Fatalf("PROJECT_ID binding = %#v, want region's carried value bound and active", bound)
		}
	})

	t.Run("Should report a stored value that fails a changed manifest type as invalid", func(t *testing.T) {
		t.Parallel()
		service, _, _ := newService(t)
		commit(t, service, extensionSubprocessInputManifest(), initialValues)
		changed := extensionSubprocessInputManifest()
		changed.Inputs[0].Type = "boolean"
		state, err := service.inputReader().load(testutil.Context(t), instance, changed)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		ready := extensionpkg.InputReadiness(changed, state, service.getenv)
		if !slices.Equal(ready.InvalidInputs, []string{"project"}) || !slices.Contains(ready.MissingEnv, "PROJECT_ID") {
			t.Fatalf("readiness = %#v, want project invalid and blocking", ready)
		}
		requiredErr := ready.RequiredError(changed)
		described, err := json.Marshal(extensionpkg.DescribeInputState(changed, state, service.getenv))
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		required, ok := errors.AsType[*extensionpkg.InputsRequiredError](requiredErr)
		if !ok || !slices.Equal(required.InvalidInputs, []string{"project"}) {
			t.Fatalf("RequiredError() = %#v, want project reported as an invalid required input", requiredErr)
		}
		if strings.Contains(requiredErr.Error(), projectValue) || bytes.Contains(described, []byte(projectValue)) {
			t.Fatalf("invalid input leaked its value: %v %s", requiredErr, described)
		}
	})

	// An unset removes the input value everywhere it is stored; a later write of another input neither
	// resurrects it nor reports it as changed (BUG-20261122-unset-input-binding-resurrected).
	t.Run("Should keep an unset dual-consumer input unset across later writes", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		manifest := extensionSubprocessInputManifest()
		runtime, ok := service.runtime.(*fakeExtensionRuntime)
		if !ok {
			t.Fatal("extension runtime is not a fakeExtensionRuntime")
		}
		runtime.getExt.Manifest = manifest
		ctx := testutil.Context(t)
		regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
		commit(t, service, manifest, initialValues)

		if err := service.deleteExtensionSecretForProfileInstance(ctx, key, profile.ID, "REGION"); err != nil {
			t.Fatalf("deleteExtensionSecretForProfileInstance() error = %v", err)
		}
		rows, err := service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if _, exists := rows["region"]; exists || secretVault.value(regionRef) != "" {
			t.Fatalf("unset left the region value behind: rows=%#v", rows)
		}
		state, err := service.inputReader().load(ctx, instance, manifest)
		if err != nil {
			t.Fatalf("load() error = %v", err)
		}
		if setup := extensionpkg.DescribeInputSetup(manifest, state, service.getenv); !slices.Equal(
			setup.Missing, []string{"region"},
		) {
			t.Fatalf("setup missing after unset = %#v, want region", setup.Missing)
		}

		changedAfter := func(t *testing.T, values map[string]extensioninput.Value) []string {
			t.Helper()
			binder := extensionInputBinder{service: service, partial: true}
			var changed []string
			err := service.lifecycle.withInstance(ctx, key, func() error {
				plan, err := binder.Prepare(ctx, key, profile, manifest, values)
				if err != nil {
					return err
				}
				changed = plannedInputChanges(plan)
				_, err = binder.Commit(ctx, plan)
				return err
			})
			if err != nil {
				t.Fatalf("Prepare/Commit() error = %v", err)
			}
			return changed
		}
		changed := changedAfter(t, map[string]extensioninput.Value{"project": {Value: json.RawMessage(`"other-41"`)}})
		if !slices.Equal(changed, []string{"project"}) {
			t.Fatalf("changed = %#v, want only the named project", changed)
		}
		if _, bound := bindingsByName(t, bindings)["REGION"]; bound || secretVault.value(regionRef) != "" {
			t.Fatal("a later write re-bound the unset region value")
		}

		// `secrets set` after the unset binds the input again; it stays the input's own binding.
		if _, err := service.setExtensionSecretsForProfileInstance(ctx, key, profile.ID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "REGION", Value: new("ap-south")},
			}}); err != nil {
			t.Fatalf("setExtensionSecretsForProfileInstance() error = %v", err)
		}
		if region := bindingsByName(t, bindings)["REGION"]; region.InputID != "region" {
			t.Fatalf("secrets set binding = %#v, want it linked to the region input", region)
		}
		changed = changedAfter(t, map[string]extensioninput.Value{"project": {Value: json.RawMessage(`"third-41"`)}})
		if !slices.Equal(changed, []string{"project"}) {
			t.Fatalf("changed after secrets set = %#v, want only the named project", changed)
		}
		if secretVault.value(regionRef) != "ap-south" {
			t.Fatal("a later write changed the secrets set region value")
		}
	})

	t.Run("Should discard subprocess input values on removal so a reinstall starts from defaults", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		manifest := extensionSubprocessInputManifest()
		ctx := testutil.Context(t)
		regionRef := vault.ExtensionProfileSecretRef(key.Name, profile.ID, "", "REGION")
		commit(t, service, manifest, initialValues)

		scopes := []extensionpkg.InstallationScope{{ProfileID: profile.ID}}
		retirement, err := service.retireExtensionBindingScopes(ctx, key.Name, scopes)
		if err != nil {
			t.Fatalf("retireExtensionBindingScopes() error = %v", err)
		}
		rows, err := service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if _, exists := rows["region"]; exists || secretVault.value(regionRef) != "" {
			t.Fatalf("removal kept the region value: rows=%#v", rows)
		}
		_, err = extensionInputBinder{service: service}.Prepare(ctx, key, profile, manifest,
			map[string]extensioninput.Value{"project": {Value: json.RawMessage(`"` + projectValue + `"`)}})
		required, ok := errors.AsType[*extensionpkg.InputsRequiredError](err)
		if !ok || !slices.Equal(required.MissingInputs, []string{"region"}) {
			t.Fatalf("reinstall Prepare() error = %v, want region missing instead of carried forward", err)
		}

		// A compensated removal restores the input row with the bindings.
		if err := retirement.rollback(ctx, service); err != nil {
			t.Fatalf("rollback() error = %v", err)
		}
		rows, err = service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if string(rows["region"].Value) != `"eu-west"` || bindingsByName(t, bindings)["REGION"].InputID != "region" {
			t.Fatalf("rollback rows=%#v, want the region row and binding restored", rows)
		}
	})

	t.Run("Should keep the typed row of an input whose binding is inactive on removal", func(t *testing.T) {
		t.Parallel()
		service, bindings, _ := newService(t)
		manifest := extensionSubprocessInputManifest()
		ctx := testutil.Context(t)
		commit(t, service, manifest, initialValues)
		region := bindingsByName(t, bindings)["REGION"]
		region.Inactive = true
		if err := bindings.PutEnvBinding(ctx, region); err != nil {
			t.Fatalf("PutEnvBinding() error = %v", err)
		}

		scopes := []extensionpkg.InstallationScope{{ProfileID: profile.ID}}
		if _, err := service.retireExtensionBindingScopes(ctx, key.Name, scopes); err != nil {
			t.Fatalf("retireExtensionBindingScopes() error = %v", err)
		}
		rows, err := service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if string(rows["region"].Value) != `"eu-west"` {
			t.Fatalf("removal rows=%#v, want the region row an inactive binding no longer mirrors", rows)
		}
	})

	t.Run("Should unset the typed row of the input the binding stores after a manifest rebind", func(t *testing.T) {
		t.Parallel()
		service, _, _ := newService(t)
		ctx := testutil.Context(t)
		commit(t, service, extensionSubprocessInputManifest(), initialValues)
		rows, err := service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		zone := rows["region"]
		if err := service.inputs.Apply(
			ctx,
			instance,
			[]extensioninput.Mutation{{InputID: "zone", After: &zone}},
		); err != nil {
			t.Fatalf("Apply(zone) error = %v", err)
		}
		updated := extensionSubprocessInputManifest()
		updated.Inputs[1].ID = "zone"
		updated.Resources.MCPServers["server"].Env["REGION"] = "zone"
		runtime, ok := service.runtime.(*fakeExtensionRuntime)
		if !ok {
			t.Fatal("extension runtime is not a fakeExtensionRuntime")
		}
		runtime.getExt.Manifest = updated

		if err := service.deleteExtensionSecretForProfileInstance(ctx, key, profile.ID, "REGION"); err != nil {
			t.Fatalf("deleteExtensionSecretForProfileInstance() error = %v", err)
		}
		rows, err = service.inputs.List(ctx, instance)
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if _, exists := rows["region"]; exists {
			t.Fatalf("unset kept the row of the stored region link: rows=%#v", rows)
		}
		if _, exists := rows["zone"]; !exists {
			t.Fatalf("unset deleted the row of the manifest's current zone input: rows=%#v", rows)
		}
	})

	t.Run("Should refuse a foreign Vault ref for an env binding linked to a typed input", func(t *testing.T) {
		t.Parallel()
		service, bindings, secretVault := newService(t)
		manifest := extensionSubprocessInputManifest()
		runtime, ok := service.runtime.(*fakeExtensionRuntime)
		if !ok {
			t.Fatal("extension runtime is not a fakeExtensionRuntime")
		}
		runtime.getExt.Manifest = manifest
		ctx := testutil.Context(t)
		commit(t, service, manifest, initialValues)
		before := bindingsByName(t, bindings)["REGION"]
		foreignRef := vault.ExtensionProfileSecretRef(key.Name, "another-profile", "", "REGION")
		secretVault.seed(foreignRef, "extension-env", "foreign-region")

		_, err := service.setExtensionSecretsForProfileInstance(ctx, key, profile.ID,
			contract.SetExtensionSecretsRequest{Bindings: []contract.ExtensionSecretBindingInput{
				{EnvName: "REGION", VaultRef: &foreignRef},
			}})
		if !errors.Is(err, extensionpkg.ErrExtensionEnvBindingInvalid) {
			t.Fatalf("foreign input-linked ref error = %v, want ErrExtensionEnvBindingInvalid", err)
		}
		if after := bindingsByName(t, bindings)["REGION"]; after.SecretRef != before.SecretRef {
			t.Fatalf("refused bind changed the region binding: %#v", after)
		}
	})
}

func extensionSubprocessInputManifest() *extensionpkg.Manifest {
	return &extensionpkg.Manifest{
		Name: "kit",
		Inputs: []extensionpkg.ManifestInput{
			{
				ID: "project", Prompt: "Project", Type: "identifier", Required: true,
				Binding: marketplace.InputBinding{Type: "env", Name: "PROJECT_ID"},
			},
			{
				ID: "region", Prompt: "Region", Type: "string", Required: true,
				Binding: marketplace.InputBinding{Type: "env", Name: "REGION"},
			},
		},
		RequiresEnv:         []string{"PROJECT_ID", "REGION"},
		DeclaredRequiresEnv: []string{"PROJECT_ID", "REGION"},
		MinCompozyVersion:   "0.7.9",
		Resources: extensionpkg.ResourcesConfig{MCPServers: map[string]extensionpkg.MCPServerConfig{
			"server": {Command: "server", Env: map[string]string{"REGION": "region"}},
		}},
	}
}
