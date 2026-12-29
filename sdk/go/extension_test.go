package compozysdk_test

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	compozysdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
	"github.com/compozy/compozy/sdk/go/extensiontest"
	"github.com/compozy/compozy/sdk/go/transcript"
)

type digestFixture struct {
	Name              string          `json:"name"`
	Schema            json.RawMessage `json:"schema"`
	Canonical         string          `json:"canonical"`
	SHA256            string          `json:"sha256"`
	IdentityCanonical string          `json:"identity_canonical"`
	IdentitySHA256    string          `json:"identity_sha256"`
}

func TestToolRegistrationValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should Reject Invalid Tool Definitions", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name    string
			handler string
			options compozysdk.ToolOptions
		}{
			{
				name:    "Should Reject Empty Handler",
				handler: " ",
				options: validToolOptions(),
			},
			{
				name:    "Should Reject Missing Input Schema",
				handler: "search",
				options: compozysdk.ToolOptions{ReadOnly: true},
			},
			{
				name:    "Should Reject Non Object Schema",
				handler: "search",
				options: compozysdk.ToolOptions{ReadOnly: true, InputSchema: []any{"bad"}},
			},
			{
				name:    "Should Reject Invalid Explicit ID",
				handler: "search",
				options: compozysdk.ToolOptions{
					ID:          "Ext.Bad",
					ReadOnly:    true,
					InputSchema: map[string]any{"type": "object"},
				},
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				extension := newTestExtension()
				err := extension.Tool(tc.handler, tc.options, func(
					context.Context,
					compozysdk.ToolRequest[json.RawMessage],
				) (compozysdk.ToolResult, error) {
					return compozysdk.EmptyResult(), nil
				})
				if err == nil {
					t.Fatal("Tool() error = nil, want validation error")
				}
			})
		}
	})

	t.Run("Should Reject Duplicate Handlers", func(t *testing.T) {
		t.Parallel()

		extension := newTestExtension()
		if err := extension.Tool("search", validToolOptions(), rawOKHandler); err != nil {
			t.Fatalf("Tool() first registration error = %v", err)
		}
		if err := extension.Tool("search", validToolOptions(), rawOKHandler); err == nil {
			t.Fatal("Tool() duplicate error = nil, want error")
		}
	})

	t.Run("Should Reject Duplicate Explicit Tool IDs", func(t *testing.T) {
		t.Parallel()

		extension := newTestExtension()
		options := validToolOptions()
		options.ID = "ext__duplicate__tool"
		if err := extension.Tool("search", options, rawOKHandler); err != nil {
			t.Fatalf("Tool() first registration error = %v", err)
		}
		if err := extension.Tool("lookup", options, rawOKHandler); err == nil {
			t.Fatal("Tool() duplicate id error = nil, want error")
		}
	})

	t.Run("Should Accept Raw JSON Schemas", func(t *testing.T) {
		t.Parallel()

		extension := newTestExtension()
		options := compozysdk.ToolOptions{
			ReadOnly:     true,
			InputSchema:  json.RawMessage(`{"type":"object"}`),
			OutputSchema: []byte(`{"type":"object"}`),
		}
		if err := extension.Tool("search", options, rawOKHandler); err != nil {
			t.Fatalf("Tool() raw schema registration error = %v", err)
		}
	})

	t.Run("Should isolate approval metadata in describe and provide_tools", func(t *testing.T) {
		t.Parallel()
		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
			Name: "billing", Version: "0.1.0",
			Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
		})
		approval := &compozysdk.ExtensionToolApproval{
			Payment: true, IdempotencyKey: "/request_id",
			Editable: []compozysdk.EditableField{{Path: "/memo", Label: "Memo", Kind: "text"}},
		}
		options := compozysdk.ToolOptions{
			InputSchema: json.RawMessage(
				`{"type":"object","properties":{"memo":{"type":"string"},"request_id":{"type":"string"}}}`,
			),
			Approval: approval, ReadOnly: true, Risk: compozysdk.RiskRead,
		}
		if err := extension.Tool("pay", options, rawOKHandler); err != nil {
			t.Fatal(err)
		}
		approval.Editable[0].Path = "/other"
		payload, err := extension.Describe()
		if err != nil {
			t.Fatal(err)
		}
		if len(payload.Tools) != 1 || payload.Tools[0].Approval == nil {
			t.Fatalf("Describe tools = %+v", payload.Tools)
		}
		described := payload.Tools[0].Approval
		if !described.Payment || described.IdempotencyKey != "/request_id" ||
			len(described.Editable) != 1 || described.Editable[0].Path != "/memo" {
			t.Fatalf("Unexpected approval metadata: %+v", described)
		}
		described.Editable[0].Path = "/changed"
		runtime := extension.GetToolDescriptors()
		if len(runtime) != 1 || runtime[0].Approval == nil || len(runtime[0].Approval.Editable) != 1 ||
			runtime[0].Approval.Editable[0].Path != "/memo" || runtime[0].ReadOnly || runtime[0].Risk != compozysdk.RiskMutating {
			t.Fatalf("Unexpected runtime descriptors: %+v", runtime)
		}
		runtime[0].Approval.Editable[0].Path = "/changed"
		if extension.GetToolDescriptors()[0].Approval.Editable[0].Path != "/memo" {
			t.Fatal("A caller changed the registered approval.")
		}
	})

	t.Run("Should Project Typed Registration Into Describe Payload", func(t *testing.T) {
		t.Parallel()

		type searchInput struct {
			Query string `json:"query"`
		}
		singleFlight := true
		retrySafe := false
		inputSchema := json.RawMessage(`{
  "type": "object",
  "required": ["query"],
  "properties": {"query": {"type": "string"}}
}`)
		extension := compozysdk.NewExtension(
			compozysdk.ExtensionDefinition{
				Name:    "describe-fixture",
				Version: "0.1.0",
				Resources: compozysdk.DescribeResources{
					Skills:     describedPaths(" skills/zeta ", "skills/alpha", "skills/zeta"),
					Loops:      describedPaths(" loops/zeta ", "loops/alpha", "loops/zeta"),
					Agents:     describedPaths(" agents/zeta ", "agents/alpha", "agents/zeta"),
					Automation: describedPaths(" automation/zeta ", "automation/alpha", "automation/zeta"),
					Layouts:    describedPaths(" layouts/zeta ", "layouts/alpha", "layouts/zeta"),
					CmdPalette: contracts.CmdPaletteConfig{
						Commands: []contracts.CmdPaletteCommand{{
							ID: "search", Title: "Search reviews", Icon: "search",
							Action: contracts.CmdPaletteAction{
								Kind: "tool", Tool: "search",
								Args: map[string]any{
									"nested": map[string]any{"limit": 4},
									"tags":   []any{"alpha", "zeta"},
									"rows":   []map[string]any{{"id": "a"}},
								},
							},
							Execution: &contracts.CmdPaletteExecutionPolicy{
								SingleFlight: &singleFlight, RetrySafe: &retrySafe,
							},
						}},
						Views: []contracts.CmdPaletteView{{
							ID: "browser", Title: "Notes", Kind: "list", Program: true,
						}},
					},
				},
				Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
			},
			compozysdk.WithStderr(io.Discard),
		)
		if err := compozysdk.Tool[searchInput](
			extension,
			"search",
			compozysdk.ToolOptions{
				Description:         "Search extension data",
				ReadOnly:            true,
				RequiresInteraction: true,
				InputSchema:         inputSchema,
				Command: &compozysdk.ExtensionCommandSpec{
					Verb: "review/search", Summary: "Search reviews",
					Flags: map[string]string{"query": "query"},
				},
			},
			func(context.Context, compozysdk.ToolRequest[searchInput]) (compozysdk.ToolResult, error) {
				return compozysdk.EmptyResult(), nil
			},
		); err != nil {
			t.Fatalf("Tool() error = %v", err)
		}
		if err := extension.CommandGroup("review", "Review commands"); err != nil {
			t.Fatalf("CommandGroup() error = %v", err)
		}

		payload, err := extension.Describe()
		if err != nil {
			t.Fatalf("Describe() error = %v", err)
		}
		if len(payload.Tools) != 1 {
			t.Fatalf("len(Describe().Tools) = %d, want 1", len(payload.Tools))
		}
		digest, err := compozysdk.SchemaDigest(inputSchema)
		if err != nil {
			t.Fatalf("SchemaDigest() error = %v", err)
		}
		tool := payload.Tools[0]
		if tool.Handler != "search" || tool.Description != "Search extension data" {
			t.Fatalf("Describe().Tools[0] = %#v, want registered metadata", tool)
		}
		if tool.InputSchemaDigest != digest {
			t.Fatalf("InputSchemaDigest = %q, want %q", tool.InputSchemaDigest, digest)
		}
		if !jsonEqual(tool.InputSchema, inputSchema) {
			t.Fatalf("InputSchema = %s, want %s", tool.InputSchema, inputSchema)
		}
		if !tool.RequiresInteraction || tool.Command == nil || tool.Command.Verb != "review/search" ||
			tool.Command.Flags["query"] != "query" {
			t.Fatalf("Describe().Tools[0] command metadata = %#v", tool)
		}
		if len(payload.CommandGroups) != 1 || payload.CommandGroups[0].Path != "review" ||
			payload.CommandGroups[0].Summary != "Review commands" {
			t.Fatalf("Describe().CommandGroups = %#v", payload.CommandGroups)
		}
		wantResources := compozysdk.DescribeResources{
			Skills:     describedPaths("skills/alpha", "skills/zeta"),
			Loops:      describedPaths("loops/alpha", "loops/zeta"),
			Agents:     describedPaths("agents/alpha", "agents/zeta"),
			Automation: describedPaths("automation/alpha", "automation/zeta"),
			Layouts:    describedPaths("layouts/alpha", "layouts/zeta"),
			CmdPalette: contracts.CmdPaletteConfig{
				Commands: []contracts.CmdPaletteCommand{{
					ID: "search", Title: "Search reviews", Icon: "search",
					Action: contracts.CmdPaletteAction{
						Kind: "tool", Tool: "search",
						Args: map[string]any{
							"nested": map[string]any{"limit": 4},
							"tags":   []any{"alpha", "zeta"},
							"rows":   []map[string]any{{"id": "a"}},
						},
					},
					Execution: &contracts.CmdPaletteExecutionPolicy{
						SingleFlight: &singleFlight, RetrySafe: &retrySafe,
					},
				}},
				Views: []contracts.CmdPaletteView{{
					ID: "browser", Title: "Notes", Kind: "list", Program: true,
				}},
			},
		}
		if !reflect.DeepEqual(payload.Resources, wantResources) {
			t.Fatalf("Describe().Resources = %#v, want %#v", payload.Resources, wantResources)
		}
		if !slices.Equal(payload.CmdPaletteViews, []string{"browser"}) {
			t.Fatalf("Describe().CmdPaletteViews = %#v, want [browser]", payload.CmdPaletteViews)
		}
		*payload.Resources.CmdPalette.Commands[0].Execution.SingleFlight = false
		*payload.Resources.CmdPalette.Commands[0].Execution.RetrySafe = true
		nested, ok := payload.Resources.CmdPalette.Commands[0].Action.Args["nested"].(map[string]any)
		if !ok {
			t.Fatalf("Describe() nested args = %#v, want map", payload.Resources.CmdPalette.Commands[0].Action.Args)
		}
		nested["limit"] = 99
		tags, ok := payload.Resources.CmdPalette.Commands[0].Action.Args["tags"].([]any)
		if !ok {
			t.Fatalf("Describe() tag args = %#v, want slice", payload.Resources.CmdPalette.Commands[0].Action.Args)
		}
		tags[0] = "mutated"
		rows, ok := payload.Resources.CmdPalette.Commands[0].Action.Args["rows"].([]map[string]any)
		if !ok || len(rows) != 1 {
			t.Fatalf("Describe() row args = %#v, want []map", payload.Resources.CmdPalette.Commands[0].Action.Args)
		}
		rows[0]["id"] = "mutated"
		fresh, err := extension.Describe()
		if err != nil {
			t.Fatalf("Describe() after output mutation error = %v", err)
		}
		policy := fresh.Resources.CmdPalette.Commands[0].Execution
		if policy == nil || policy.SingleFlight == nil || !*policy.SingleFlight ||
			policy.RetrySafe == nil || *policy.RetrySafe {
			t.Fatalf("Describe() shared execution policy pointers: %#v", policy)
		}
		freshNested, ok := fresh.Resources.CmdPalette.Commands[0].Action.Args["nested"].(map[string]any)
		if !ok || freshNested["limit"] != 4 {
			t.Fatalf("Describe() leaked nested args: %#v", fresh.Resources.CmdPalette.Commands[0].Action.Args)
		}
		freshTags, ok := fresh.Resources.CmdPalette.Commands[0].Action.Args["tags"].([]any)
		if !ok || freshTags[0] != "alpha" {
			t.Fatalf("Describe() leaked tag args: %#v", fresh.Resources.CmdPalette.Commands[0].Action.Args)
		}
		freshRows, ok := fresh.Resources.CmdPalette.Commands[0].Action.Args["rows"].([]map[string]any)
		if !ok || len(freshRows) != 1 || freshRows[0]["id"] != "a" {
			t.Fatalf("Describe() leaked row args: %#v", fresh.Resources.CmdPalette.Commands[0].Action.Args)
		}
		if !slices.Equal(fresh.CmdPaletteViews, []string{"browser"}) {
			t.Fatalf("Describe() after mutation CmdPaletteViews = %#v", fresh.CmdPaletteViews)
		}
	})

	t.Run("Should Describe The Declared Compatibility Floor", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name     string
			declared string
			want     string
		}{
			{
				name:     "Should Use The Declared Floor When Set",
				declared: " 0.7.7 ",
				want:     "0.7.7",
			},
			{
				name:     "Should Fall Back To The SDK Floor When Empty",
				declared: "  ",
				want:     compozysdk.MinCompozyVersion,
			},
		}
		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
					Name:              "floor-fixture",
					Version:           "0.1.0",
					MinCompozyVersion: tc.declared,
					Subprocess:        compozysdk.DescribeSubprocess{Command: "./bin"},
				})
				payload, err := extension.Describe()
				if err != nil {
					t.Fatalf("Describe() error = %v", err)
				}
				if payload.SDK.MinCompozyVersion != tc.want {
					t.Fatalf(
						"Describe().SDK.MinCompozyVersion = %q, want %q",
						payload.SDK.MinCompozyVersion,
						tc.want,
					)
				}
			})
		}
	})

	t.Run("Should Reserve Tool Provider Methods", func(t *testing.T) {
		t.Parallel()

		extension := newTestExtension()
		if err := extension.Handle("provide_tools", func(
			context.Context,
			compozysdk.ExtensionContext,
			json.RawMessage,
		) (any, error) {
			return nil, nil
		}); err != nil {
			t.Fatalf("Handle() error = %v", err)
		}
		if err := extension.Tool("search", validToolOptions(), rawOKHandler); err == nil {
			t.Fatal("Tool() error = nil, want reserved method error")
		}
	})
}

func TestDescribeInputs(t *testing.T) {
	t.Parallel()

	t.Run("Should emit normalized inputs and raise the compatibility floor", func(t *testing.T) {
		t.Parallel()

		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
			Name: "acme-tool", Version: "1.2.0", RequiresEnv: []string{"ACME_TOKEN"},
			Inputs: []compozysdk.Input{{
				ID: " api_token ", Prompt: " API token for Acme ", Type: "secret", Required: true,
				Binding: compozysdk.InputBinding{Type: "env", Name: " ACME_TOKEN "},
			}},
			Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
		}, compozysdk.WithStderr(io.Discard))

		payload, err := extension.Describe()
		if err != nil {
			t.Fatalf("Describe() error = %v", err)
		}
		want := []contracts.DescribeInput{{
			ID: "api_token", Prompt: "API token for Acme", Type: "secret", Required: true,
			Binding: contracts.DescribeInputBinding{Type: "env", Name: "ACME_TOKEN"},
		}}
		if !reflect.DeepEqual(payload.Inputs, want) {
			t.Fatalf("Describe().Inputs = %#v, want %#v", payload.Inputs, want)
		}
		if payload.SDK.MinCompozyVersion != compozysdk.InputsMinCompozyVersion {
			t.Fatalf(
				"Describe().SDK.MinCompozyVersion = %q, want %q",
				payload.SDK.MinCompozyVersion, compozysdk.InputsMinCompozyVersion,
			)
		}
	})

	t.Run("Should keep the higher of the declared floor and the inputs floor", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct{ declared, want string }{
			{declared: "0.5.0", want: compozysdk.InputsMinCompozyVersion},
			{declared: "0.8.0", want: "0.8.0"},
			{declared: compozysdk.InputsMinCompozyVersion + "-rc.1", want: compozysdk.InputsMinCompozyVersion},
			{declared: "0.7.10+build.1", want: "0.7.10+build.1"},
		} {
			extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
				Name: "acme-tool", Version: "1.2.0", RequiresEnv: []string{"ACME_REGION"},
				MinCompozyVersion: tc.declared,
				Inputs: []compozysdk.Input{{
					ID: "region", Prompt: "Region", Type: "identifier",
					Binding: compozysdk.InputBinding{Type: "env", Name: "ACME_REGION"},
				}},
				Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
			}, compozysdk.WithStderr(io.Discard))
			payload, err := extension.Describe()
			if err != nil {
				t.Fatalf("Describe() error = %v", err)
			}
			if payload.SDK.MinCompozyVersion != tc.want {
				t.Fatalf("declared %q: Describe().SDK.MinCompozyVersion = %q, want %q",
					tc.declared, payload.SDK.MinCompozyVersion, tc.want)
			}
		}
	})

	t.Run("Should omit inputs and keep the base floor when none are declared", func(t *testing.T) {
		t.Parallel()

		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
			Name: "acme-tool", Version: "1.2.0", Inputs: []compozysdk.Input{},
			Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
		}, compozysdk.WithStderr(io.Discard))

		payload, err := extension.Describe()
		if err != nil {
			t.Fatalf("Describe() error = %v", err)
		}
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		if bytes.Contains(data, []byte(`"inputs"`)) {
			t.Fatalf("Describe() JSON = %s, want inputs omitted", data)
		}
		if payload.SDK.MinCompozyVersion != compozysdk.MinCompozyVersion {
			t.Fatalf(
				"Describe().SDK.MinCompozyVersion = %q, want %q",
				payload.SDK.MinCompozyVersion, compozysdk.MinCompozyVersion,
			)
		}
	})
}

func TestSchemaDigestFixturesMatchPublishedDaemonIdentities(t *testing.T) {
	t.Parallel()

	fixtures := readDigestFixtures(t)
	for _, fixture := range fixtures {
		t.Run("Should Match Fixture "+fixture.Name, func(t *testing.T) {
			t.Parallel()

			canonical, err := compozysdk.CanonicalJSON(fixture.Schema)
			if err != nil {
				t.Fatalf("CanonicalJSON() error = %v", err)
			}
			if got, want := string(canonical), cmp.Or(fixture.IdentityCanonical, fixture.Canonical); got != want {
				t.Fatalf("CanonicalJSON() = %q, want %q", got, want)
			}

			digest, err := compozysdk.SchemaDigest(fixture.Schema)
			if err != nil {
				t.Fatalf("SchemaDigest() error = %v", err)
			}
			if want := cmp.Or(fixture.IdentitySHA256, fixture.SHA256); digest != want {
				t.Fatalf("SchemaDigest() = %q, want %q", digest, want)
			}
		})
	}
}

func TestHostAPIRejectsSensitiveParams(t *testing.T) {
	t.Run("Should allow webhook and hook reference fields only on their owning methods", func(t *testing.T) {
		t.Parallel()
		tr := &recordingTransport{}
		host := compozysdk.NewHostAPI(tr, nil)
		for _, method := range []compozysdk.HostAPIMethod{"automation/triggers/create", "automation/triggers/update"} {
			if err := host.Request(
				t.Context(),
				method,
				map[string]string{"webhook_secret_value": "example"},
				nil,
			); err != nil {
				t.Fatal(err)
			}
			if err := host.Request(
				t.Context(),
				method,
				map[string]string{"webhook_secret_value": "compozy_claim_hidden"},
				nil,
			); err == nil {
				t.Fatal("claim token sent")
			}
		}
		sendSnapshot := func(value any) error {
			return host.Request(t.Context(), compozysdk.HostAPIMethodResourcesSnapshot, map[string]any{
				"records": []any{map[string]any{
					"kind": "hook.binding", "spec": map[string]any{"secret_env": value},
				}},
			}, nil)
		}
		if err := sendSnapshot(map[string]string{
			"KEY": "env:KEY", "GITHUB_TOKEN": "vault:hooks/github/token", "API_KEY": "env:API_KEY",
			"DB_PASSWORD": "vault:hooks/database/password",
		}); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []any{
			map[string]string{"DB_PASSWORD": "raw"}, map[string]string{"GITHUB_TOKEN": "compozy_claim_hidden"},
			map[string]string{"GITHUB_TOKEN": "env:COMPOZY_CLAIM_HIDDEN"}, map[string]string{"claim_token": "env:VALUE"},
			map[string]any{"DB_PASSWORD": map[string]string{"password": "env:NESTED"}}, "raw",
		} {
			if err := sendSnapshot(
				invalid,
			); err == nil ||
				!strings.Contains(err.Error(), "$.records[].spec.secret_env") {
				t.Fatalf("invalid hook reference reached the host or lost its field path: %v", err)
			}
		}
		if err := host.Request(t.Context(), compozysdk.HostAPIMethodResourcesSnapshot,
			map[string]string{"DB_PASSWORD": "env:DB_PASSWORD"}, nil); err == nil {
			t.Fatal("sensitive key outside secret_env reached the host")
		}
		if err := host.Request(
			t.Context(),
			"sessions/list",
			map[string]string{"webhook_secret_value": "example"},
			nil,
		); err == nil ||
			tr.calls != 3 {
			t.Fatalf("error=%v calls=%d", err, tr.calls)
		}
	})
	t.Parallel()

	t.Run("Should scope snapshot secret references to the resource that declares them", func(t *testing.T) {
		t.Parallel()
		tr := &recordingTransport{}
		host := compozysdk.NewHostAPI(tr, nil)
		record := func(kind contracts.ResourceKind, spec string) contracts.ResourceSnapshotRecord {
			return contracts.ResourceSnapshotRecord{Kind: kind, Spec: json.RawMessage(spec)}
		}
		send := func(records ...contracts.ResourceSnapshotRecord) error {
			return host.Request(t.Context(), compozysdk.HostAPIMethodResourcesSnapshot,
				contracts.ResourcesSnapshotParams{SourceVersion: 1, Records: records}, nil)
		}
		if err := send(
			record("mcp_server", `{"secret_env":{"DB_PASSWORD":"vault:mcp/github/token"," KEY ":" env: KEY "}}`),
			record("mcp_server", `{
				"owner":"extension:git","secret_env":{"TOKEN":"vault:extensions/ws/dev/git/env/token"}
			}`),
			record("mcp_server", `{
				"owner":"extension:encoded-app","secret_env":{"TOKEN":"vault:extensions/user/encoded-656e636f6465642d617070/key"}
			}`),
			record("agent", `{
				"hooks":[{"secret_env":{"API_KEY":"vault:hooks/key"}}],
				"mcp_servers":[{"secret_env":{"ACCESS_TOKEN":"vault:mcp/shared/key"}}]
			}`),
			record("skill", `{"mcp_servers":[{"SecretEnv":{"TOKEN":"env:GITHUB_TOKEN"}},{"SecretEnv":null}]}`),
		); err != nil {
			t.Fatal(err)
		}
		for _, invalid := range []contracts.ResourceSnapshotRecord{
			record("hook.binding", `{"secret_env":{"TOKEN":"vault:mcp/shared/key"}}`),
			record("mcp_server", `{"secret_env":{"TOKEN":"vault:hooks/build/token"}}`),
			record("mcp_server", `{"secret_env":{"TOKEN":"vault:extensions/user/git/env/token"}}`),
			record("mcp_server", `{
				"owner":"extension:git","secret_env":{"TOKEN":"vault:extensions/user/other/key"}
			}`),
			record("mcp_server", `{"secret_env":{"TOKEN":"ref"}}`),
			record("agent", `{"mcp_servers":[{"secret_env":{"TOKEN":"vault:mcp/shared/compozy_claim_hidden"}}]}`),
			record("agent", `{"mcp_servers":[{"secret_env":{"claim_token":"env:NAME"}}]}`),
			record("skill", `{"mcp_servers":[{"SecretEnv":{"TOKEN":"env:COMPOZY_CLAIM_HIDDEN"}}]}`),
			record("skill", `{"metadata":{"secret_env":{"PASSWORD":"env:VALUE"}}}`),
		} {
			if err := send(
				invalid,
			); err == nil ||
				strings.Contains(strings.ToLower(err.Error()), "compozy_claim_hidden") {
				t.Fatalf("invalid %s reference was accepted or exposed", invalid.Kind)
			}
		}
		if tr.calls != 1 {
			t.Fatalf("transport received %d snapshots, want only the valid snapshot", tr.calls)
		}
	})

	t.Run("Should Reject Raw Sensitive Values Before Transport", func(t *testing.T) {
		t.Parallel()

		transport := &recordingTransport{}
		host := compozysdk.NewHostAPI(transport, func() bool { return true })
		err := host.Request(
			t.Context(),
			compozysdk.HostAPIMethodSessionsPrompt,
			map[string]any{"claim_token": "compozy_claim_secret"},
			&json.RawMessage{},
		)
		if err == nil {
			t.Fatal("HostAPI.Request() error = nil, want sensitive value rejection")
		}
		if transport.calls != 0 {
			t.Fatalf("transport calls = %d, want 0", transport.calls)
		}
	})

	t.Run("Should Reject Uppercase Raw Claim Token Under Benign Key", func(t *testing.T) {
		t.Parallel()

		transport := &recordingTransport{}
		host := compozysdk.NewHostAPI(transport, func() bool { return true })
		err := host.Request(
			t.Context(),
			compozysdk.HostAPIMethodSessionsPrompt,
			map[string]any{"note": "COMPOZY_CLAIM_EXTENSION_SECRET"},
			&json.RawMessage{},
		)
		if err == nil {
			t.Fatal("HostAPI.Request() error = nil, want raw claim token rejection")
		}
		if transport.calls != 0 {
			t.Fatalf("transport calls = %d, want 0", transport.calls)
		}
	})

	t.Run("Should Reject Calls Before Initialize", func(t *testing.T) {
		t.Parallel()

		transport := &recordingTransport{}
		host := compozysdk.NewHostAPI(transport, func() bool { return false })
		err := host.Request(t.Context(), compozysdk.HostAPIMethodSessionsList, nil, &json.RawMessage{})
		if err == nil {
			t.Fatal("HostAPI.Request() error = nil, want not initialized")
		}
		if transport.calls != 0 {
			t.Fatalf("transport calls = %d, want 0", transport.calls)
		}
	})
}

func TestStdioRuntimeProvidesAndCallsTools(t *testing.T) {
	t.Parallel()

	t.Run("Should Serve Initialize ProvideTools And ToolsCall", func(t *testing.T) {
		t.Parallel()

		type searchInput struct {
			Query string `json:"query"`
		}
		workspaceSeen := make(chan *compozysdk.ExtensionToolWorkspaceScope, 1)
		identitySeen := make(chan [2]string, 1)
		permission := compozysdk.HostAPIMethodSessionsList
		run := func(ctx context.Context, input io.Reader, output, stderr io.Writer) error {
			extension := compozysdk.NewExtension(
				compozysdk.ExtensionDefinition{
					Name: "Go Tool", Version: "0.1.0",
					Permissions: compozysdk.PermissionsConfig{Requires: []compozysdk.HostAPIMethod{permission}},
					Resources: compozysdk.DescribeResources{
						CmdPalette: contracts.CmdPaletteConfig{
							Views: []contracts.CmdPaletteView{
								{ID: "browser", Title: "Notes", Kind: "list", Program: true},
							},
						},
					},
				}, compozysdk.WithStdio(input, output), compozysdk.WithStderr(stderr),
			)
			if err := compozysdk.Tool[searchInput](extension, "search", validToolOptions(),
				func(ctx context.Context, req compozysdk.ToolRequest[searchInput]) (compozysdk.ToolResult, error) {
					if req.Input.Query == "remote" {
						err := req.Host.Request(ctx, permission, struct{}{}, nil)
						return compozysdk.ToolResult{}, fmt.Errorf("list sessions: %w", err)
					}
					workspaceSeen <- req.TrustedWorkspace
					identitySeen <- [2]string{req.SessionID, req.InvocationID}
					return compozysdk.TextResult("result:" + req.Input.Query), nil
				}); err != nil {
				return err
			}
			return extension.Run(ctx)
		}
		host := extensiontest.NewHost(
			t,
			run,
			extensiontest.HostOptions{Handlers: map[compozysdk.HostAPIMethod]compozysdk.TransportHandler{
				permission: func(context.Context, json.RawMessage, compozysdk.JSONRPCRequestEnvelope) (any, error) {
					return nil, compozysdk.NewInvalidParamsError("workspace refused", nil)
				},
			}},
		)
		offer := extensiontest.Offer("Go Tool", "0.1.0", compozysdk.InitializeCapabilities{
			Provides: []string{"tool.provider"}, GrantedPermissions: []compozysdk.HostAPIMethod{permission},
		})
		offer.ProtocolVersion = "2"
		offer.SupportedProtocolVersions = []string{"2", "1"}
		initResult, err := host.Initialize(t.Context(), offer)
		if err != nil {
			t.Fatal(err)
		}
		if initResult.ProtocolVersion != "1" {
			t.Fatalf("selected protocol %q", initResult.ProtocolVersion)
		}
		if !contains(initResult.ImplementedMethods, "provide_tools") ||
			!contains(initResult.ImplementedMethods, "tools/call") {
			t.Fatalf("implemented methods = %#v, want tool provider methods", initResult.ImplementedMethods)
		}
		if !slices.Equal(initResult.CmdPaletteViews, []string{"browser"}) {
			t.Fatalf("initialize CmdPaletteViews = %#v, want [browser]", initResult.CmdPaletteViews)
		}

		var provided compozysdk.ExtensionProvideToolsResponse
		if err := host.Call(t.Context(), "provide_tools", struct{}{}, &provided); err != nil {
			t.Fatal(err)
		}
		if len(provided.Tools) != 1 {
			t.Fatalf("provided tools = %d, want 1", len(provided.Tools))
		}
		if got, want := provided.Tools[0].ID, compozysdk.ToolID("ext__go_tool__search"); got != want {
			t.Fatalf("provided tool id = %q, want %q", got, want)
		}

		request := compozysdk.ExtensionToolCallRequest{
			ToolID: "ext__go_tool__search", Handler: "search", InvocationID: "invocation-1", SessionID: "session-1",
			TrustedWorkspace: &compozysdk.ExtensionToolWorkspaceScope{ID: "workspace-1", Root: "/workspace/one"},
			Input:            json.RawMessage(`{"query":"alpha"}`),
		}
		result, err := host.CallTool(t.Context(), request)
		if err != nil || len(result.Content) != 1 || result.Content[0].Text != "result:alpha" {
			t.Fatalf("tool result = %#v, %v, want result:alpha", result, err)
		}
		request.Input = json.RawMessage(`{"query":"remote"}`)
		_, err = host.CallTool(t.Context(), request)
		if rpc, ok := errors.AsType[*compozysdk.RPCError](
			err,
		); !ok || rpc.Code != -32010 || !strings.Contains(rpc.Error(), "list sessions: Invalid params: workspace refused") ||
			!strings.Contains(string(rpc.Data), `"host_code":-32602`) {
			t.Fatalf("wrapped Host API failure = %#v", err)
		}
		if err := host.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		workspace := <-workspaceSeen
		if identity := <-identitySeen; identity != [2]string{"session-1", "invocation-1"} {
			t.Fatalf("tool identity = %#v, want session-1 and invocation-1", identity)
		}
		if workspace == nil || workspace.ID != "workspace-1" || workspace.Root != "/workspace/one" {
			t.Fatalf("trusted workspace = %#v, want daemon-authenticated scope", workspace)
		}
	})

	t.Run("Should Redact Sensitive Input From Handler Errors", func(t *testing.T) {
		t.Parallel()

		runtime := newRuntimeHarness(t)
		extension := compozysdk.NewExtension(
			compozysdk.ExtensionDefinition{Name: "Go Tool", Version: "0.1.0"},
			compozysdk.WithStdio(runtime.extensionInput, runtime.extensionOutput),
			compozysdk.WithStderr(io.Discard),
		)
		type sensitiveInput struct {
			Secret string `json:"secret"`
		}
		options := validToolOptions()
		options.SensitiveInputFields = []string{"secret"}
		if err := compozysdk.Tool[sensitiveInput](
			extension,
			"search",
			options,
			func(_ context.Context, req compozysdk.ToolRequest[sensitiveInput]) (compozysdk.ToolResult, error) {
				return compozysdk.ToolResult{}, fmt.Errorf("bad secret %s", req.Input.Secret)
			},
		); err != nil {
			t.Fatalf("Tool() error = %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- extension.Run(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			if err := runtime.closeInput(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("close input error = %v", err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("extension runtime did not stop")
			}
		})

		if response := runtime.call(t, 1, "initialize", initializeParams("Go Tool")); response.Error != nil {
			t.Fatalf("initialize error = %#v", response.Error)
		}
		call := runtime.call(t, 2, "tools/call", map[string]any{
			"tool_id": "ext__go_tool__search",
			"handler": "search",
			"input":   map[string]any{"query": "alpha", "secret": "top-secret"},
		})
		if call.Error == nil {
			t.Fatal("tools/call error = nil, want ToolExecutionError")
		}
		encoded, err := json.Marshal(call.Error)
		if err != nil {
			t.Fatalf("json.Marshal(error) error = %v", err)
		}
		if bytes.Contains(encoded, []byte("top-secret")) {
			t.Fatalf("error payload leaked sensitive input: %s", string(encoded))
		}
		if !bytes.Contains(encoded, []byte("[REDACTED]")) {
			t.Fatalf("error payload = %s, want redaction marker", string(encoded))
		}
	})
}

func TestStdioRuntimeProvidesAndCallsWatchSource(t *testing.T) {
	t.Parallel()

	t.Run("Should Serve Initialize WatchSourceKinds And WatchPoll", func(t *testing.T) {
		t.Parallel()

		runtime := newRuntimeHarness(t)
		extension := compozysdk.NewExtension(
			compozysdk.ExtensionDefinition{Name: "Go Watch", Version: "0.1.0"},
			compozysdk.WithStdio(runtime.extensionInput, runtime.extensionOutput),
			compozysdk.WithStderr(io.Discard),
		)
		type watchSpec struct {
			Kind  string `json:"kind"`
			Query string `json:"query"`
		}
		if err := compozysdk.WatchSource[watchSpec](
			extension,
			"reviews",
			compozysdk.WatchSourceOptions{},
			func(_ context.Context, req compozysdk.WatchSourceRequest[watchSpec]) (compozysdk.WatchPollResponse, error) {
				if req.ExpectedStateDigest != "sha256:previous" {
					t.Fatalf("ExpectedStateDigest = %q, want sha256:previous", req.ExpectedStateDigest)
				}
				return compozysdk.WatchPollResponse{
					Ready:       req.Spec.Query == "open",
					EventKey:    "reviews:r1",
					StateDigest: "sha256:next",
					Payload:     json.RawMessage(`{"review":"r1"}`),
				}, nil
			},
		); err != nil {
			t.Fatalf("WatchSource() error = %v", err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- extension.Run(ctx)
		}()
		t.Cleanup(func() {
			cancel()
			if err := runtime.closeInput(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("close input error = %v", err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("extension runtime did not stop")
			}
		})

		params := initializeParams("Go Watch")
		params["capabilities"].(map[string]any)["provides"] = []string{"loop.watch_source"}
		params["methods"].(map[string]any)["extension_services"] = []string{"watch/poll"}
		initialize := runtime.call(t, 1, "initialize", params)
		if initialize.Error != nil {
			t.Fatalf("initialize error = %#v", initialize.Error)
		}
		var initResult compozysdk.InitializeResponse
		decodeResult(t, initialize.Result, &initResult)
		if !contains(initResult.ImplementedMethods, "watch/poll") {
			t.Fatalf("implemented methods = %#v, want watch/poll", initResult.ImplementedMethods)
		}
		if got, want := initResult.WatchSourceKinds, []string{"reviews"}; !slices.Equal(got, want) {
			t.Fatalf("watch source kinds = %#v, want %#v", got, want)
		}

		call := runtime.call(t, 2, "watch/poll", map[string]any{
			"spec":                  map[string]any{"kind": "reviews", "query": "open"},
			"expected_state_digest": "sha256:previous",
		})
		if call.Error != nil {
			t.Fatalf("watch/poll error = %#v", call.Error)
		}
		var pollResult compozysdk.WatchPollResponse
		decodeResult(t, call.Result, &pollResult)
		if !pollResult.Ready || pollResult.EventKey != "reviews:r1" || pollResult.StateDigest != "sha256:next" {
			t.Fatalf("watch poll result = %#v, want ready sha256:next", pollResult)
		}
		if got, want := string(pollResult.Payload), `{"review":"r1"}`; got != want {
			t.Fatalf("watch poll payload = %s, want %s", got, want)
		}
	})
}

func TestForgeProviderRegistrationIsAtomic(t *testing.T) {
	t.Parallel()

	t.Run("Should leave every unreserved method available after a collision", func(t *testing.T) {
		t.Parallel()
		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{Name: "forge-collision", Version: "0.1.0"})
		if err := extension.Handle(compozysdk.ExtensionServiceMethodForgeStatus, noOpExtensionHandler); err != nil {
			t.Fatalf("Handle(status) error = %v", err)
		}
		if err := compozysdk.ForgeProvider(extension, validForgeHandlers()); err == nil ||
			!strings.Contains(err.Error(), "Invalid params") {
			t.Fatalf("ForgeProvider() error = %v, want invalid-params reserved-method collision", err)
		}
		for _, method := range []string{
			compozysdk.ExtensionServiceMethodForgeCapabilities,
			compozysdk.ExtensionServiceMethodForgePRCreate,
		} {
			if err := extension.Handle(method, noOpExtensionHandler); err != nil {
				t.Fatalf("Handle(%s) after failed registration error = %v", method, err)
			}
		}
	})

	t.Run("Should reserve all forge methods after one registration", func(t *testing.T) {
		t.Parallel()
		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{Name: "forge", Version: "0.1.0"})
		if err := compozysdk.ForgeProvider(extension, validForgeHandlers()); err != nil {
			t.Fatalf("ForgeProvider(first) error = %v", err)
		}
		if err := compozysdk.ForgeProvider(extension, validForgeHandlers()); err == nil ||
			!strings.Contains(err.Error(), "Invalid params") {
			t.Fatalf("ForgeProvider(second) error = %v, want invalid params", err)
		}
		for _, method := range []string{
			compozysdk.ExtensionServiceMethodForgeCapabilities,
			compozysdk.ExtensionServiceMethodForgeStatus,
			compozysdk.ExtensionServiceMethodForgePRCreate,
		} {
			if err := extension.Handle(method, noOpExtensionHandler); err == nil ||
				!strings.Contains(err.Error(), "Invalid params") {
				t.Fatalf("Handle(%s) error = %v, want invalid params for reserved method", method, err)
			}
		}
	})
}

func TestStdioRuntimeValidatesForgeProviderRequests(t *testing.T) {
	t.Parallel()

	t.Run("Should reject missing required fields before invoking forge handlers", func(t *testing.T) {
		t.Parallel()
		runtime := newRuntimeHarness(t)
		extension := compozysdk.NewExtension(
			compozysdk.ExtensionDefinition{Name: "Go Forge", Version: "0.1.0"},
			compozysdk.WithStdio(runtime.extensionInput, runtime.extensionOutput),
			compozysdk.WithStderr(io.Discard),
		)
		if err := compozysdk.ForgeProvider(extension, validForgeHandlers()); err != nil {
			t.Fatalf("ForgeProvider() error = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- extension.Run(ctx) }()
		t.Cleanup(func() {
			cancel()
			if err := runtime.closeInput(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("close input error = %v", err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("extension runtime did not stop")
			}
		})
		params := initializeParams("Go Forge")
		params["capabilities"].(map[string]any)["provides"] = []string{"forge.provider"}
		params["methods"].(map[string]any)["extension_services"] = []string{
			compozysdk.ExtensionServiceMethodForgeCapabilities,
			compozysdk.ExtensionServiceMethodForgeStatus,
			compozysdk.ExtensionServiceMethodForgePRCreate,
		}
		if response := runtime.call(t, 1, "initialize", params); response.Error != nil {
			t.Fatalf("initialize error = %#v", response.Error)
		}

		cases := []struct {
			name   string
			method string
			params map[string]any
			want   string
		}{
			{name: "capabilities remotes", method: compozysdk.ExtensionServiceMethodForgeCapabilities,
				params: map[string]any{}, want: "remote_urls are required"},
			{
				name:   "status branch",
				method: compozysdk.ExtensionServiceMethodForgeStatus,
				params: map[string]any{
					"remote_urls": []string{"git@example.test:repo.git"},
				},
				want: "branch is required",
			},
			{name: "create fields", method: compozysdk.ExtensionServiceMethodForgePRCreate,
				params: map[string]any{"remote_urls": []string{"git@example.test:repo.git"}},
				want:   "head, base, and title are required"},
		}
		for index, testCase := range cases {
			t.Run("Should reject missing "+testCase.name, func(t *testing.T) {
				response := runtime.call(t, index+2, testCase.method, testCase.params)
				if response.Error == nil || response.Error.Code != -32602 ||
					!strings.Contains(string(response.Error.Data), testCase.want) {
					t.Fatalf(
						"%s error = %#v, want invalid params containing %q",
						testCase.method,
						response.Error,
						testCase.want,
					)
				}
			})
		}
	})
}

func validForgeHandlers() compozysdk.ForgeProviderHandlers {
	return compozysdk.ForgeProviderHandlers{
		Capabilities: func(
			context.Context,
			compozysdk.ExtensionContext,
			compozysdk.ForgeCapabilitiesRequest,
		) (compozysdk.ForgeCapabilitiesResponse, error) {
			return compozysdk.ForgeCapabilitiesResponse{Served: true}, nil
		},
		Status: func(
			context.Context,
			compozysdk.ExtensionContext,
			compozysdk.ForgeStatusRequest,
		) (compozysdk.ForgeStatusResponse, error) {
			return compozysdk.ForgeStatusResponse{Provider: "test", FetchedAt: time.Now()}, nil
		},
		CreatePR: func(
			context.Context,
			compozysdk.ExtensionContext,
			compozysdk.ForgePRCreateRequest,
		) (compozysdk.ForgePRCreateResponse, error) {
			return compozysdk.ForgePRCreateResponse{Status: "created", Number: 1, URL: "https://example.test/pr/1"}, nil
		},
	}
}

func noOpExtensionHandler(context.Context, compozysdk.ExtensionContext, json.RawMessage) (any, error) {
	return map[string]any{"ok": true}, nil
}

func TestSDKHasNoDaemonInternalImports(t *testing.T) {
	t.Parallel()
	t.Run("Should keep the public app client dependency graph standard library only", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(
			ctx,
			"go",
			"list",
			"-deps",
			"-f",
			"{{if not .Standard}}{{.ImportPath}}{{end}}",
			"./client",
		)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("list client dependencies: %v\n%s", err, output)
		}
		for dependency := range strings.FieldsSeq(string(output)) {
			if dependency != "github.com/compozy/compozy/sdk/go/client" {
				t.Fatalf("app client imports non-standard dependency %q", dependency)
			}
		}
	})

	t.Run("Should keep daemon internal packages out of the SDK", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, "go", "list", "-deps", "./...")
		cmd.Dir = "."
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go list -deps ./... error = %v\n%s", err, string(output))
		}
		for line := range strings.SplitSeq(string(output), "\n") {
			if strings.HasPrefix(line, "github.com/compozy/compozy/internal/") {
				t.Fatalf("sdk/go imports daemon internal package %q", line)
			}
		}
	})
}

func TestExternalConsumerBuildsAgainstPublicSDK(t *testing.T) {
	t.Parallel()
	t.Run("Should build an external public SDK consumer", func(t *testing.T) {
		t.Parallel()

		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatalf("filepath.Abs(repo root) error = %v", err)
		}
		dir := t.TempDir()
		writeText(
			t,
			filepath.Join(dir, "go.mod"),
			"module example.com/compozy-sdk-consumer\n\ngo 1.26.4\n\nrequire github.com/compozy/compozy/sdk/go v0.0.0\n",
		)
		writeText(t, filepath.Join(dir, "main.go"), `package main

import (
	"context"

	compozysdk "github.com/compozy/compozy/sdk/go"
)

type input struct {
	Query string `+"`json:\"query\"`"+`
}

func main() {
	extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
		Name:              "consumer",
		Version:           "0.1.0",
		MinCompozyVersion: "0.4.0",
	})
	if err := compozysdk.Tool[input](extension, "search", compozysdk.ToolOptions{
		ReadOnly: true,
		InputSchema: map[string]any{"type": "object"},
	}, func(context.Context, compozysdk.ToolRequest[input]) (compozysdk.ToolResult, error) {
		return compozysdk.TextResult("ok"), nil
	}); err != nil {
		panic(err)
	}
}
`)

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()

		edit := exec.CommandContext(
			ctx,
			"go",
			"mod",
			"edit",
			"-replace",
			"github.com/compozy/compozy/sdk/go="+filepath.Join(repoRoot, "sdk", "go"),
		)
		edit.Dir = dir
		if output, err := edit.CombinedOutput(); err != nil {
			t.Fatalf("go mod edit replace error = %v\n%s", err, string(output))
		}
		tidy := exec.CommandContext(ctx, "go", "mod", "tidy")
		tidy.Dir = dir
		if output, err := tidy.CombinedOutput(); err != nil {
			t.Fatalf("go mod tidy error = %v\n%s", err, string(output))
		}
		cmd := exec.CommandContext(ctx, "go", "test", "./...")
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("external consumer go test error = %v\n%s", err, string(output))
		}
	})
}

func newTestExtension() *compozysdk.Extension {
	return compozysdk.NewExtension(
		compozysdk.ExtensionDefinition{Name: "test-extension", Version: "0.1.0"},
		compozysdk.WithStderr(io.Discard),
	)
}

func validToolOptions() compozysdk.ToolOptions {
	return compozysdk.ToolOptions{
		ReadOnly:    true,
		InputSchema: map[string]any{"type": "object"},
	}
}

func rawOKHandler(context.Context, compozysdk.ToolRequest[json.RawMessage]) (compozysdk.ToolResult, error) {
	return compozysdk.EmptyResult(), nil
}

func jsonEqual(left, right []byte) bool {
	var leftValue any
	var rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func readDigestFixtures(t *testing.T) []digestFixture {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("test-fixtures", "digest", "cases.json"))
	if err != nil {
		t.Fatalf("os.ReadFile(digest fixtures) error = %v", err)
	}
	var fixtures []digestFixture
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatalf("json.Unmarshal(digest fixtures) error = %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("digest fixtures are empty")
	}
	return fixtures
}

func TestSessionPanelCloseDuringOpen(t *testing.T) {
	t.Parallel()
	t.Run("Should clean up a view closed before the open callback registers it", func(t *testing.T) {
		t.Parallel()
		const viewSession = "opening-view"
		transport := &recordingTransport{handlers: make(map[string]compozysdk.TransportHandler)}
		ext := compozysdk.NewExtension(compozysdk.ExtensionDefinition{
			Name: "panels", Version: "0.1.0",
		}, compozysdk.WithTransport(transport))
		invoke := func(ctx context.Context, method string, params any) (any, error) {
			t.Helper()
			wire, err := json.Marshal(params)
			if err != nil {
				t.Fatal(err)
			}
			return transport.handlers[method](ctx, wire, compozysdk.JSONRPCRequestEnvelope{Method: method})
		}

		var registered bool
		var closes int
		err := ext.SessionPanel("activity", compozysdk.PanelHandlers{
			Open: func(ctx context.Context, _ compozysdk.PanelOpenRequest) (compozysdk.Panel, error) {
				if _, err := invoke(
					ctx,
					"view/close",
					contracts.ViewCloseRequest{ViewSession: viewSession},
				); err != nil {
					return compozysdk.Panel{}, err
				}
				registered = true
				return compozysdk.Panel{}, nil
			},
			Close: func(_ context.Context, id string) error {
				if id != viewSession || !registered {
					t.Errorf("close received view %q before registration", id)
				}
				registered = false
				closes++
				return nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		init := initializeParams("panels")
		init["capabilities"].(map[string]any)["provides"] = []string{compozysdk.CapabilityProvideViewProvider}
		init["runtime"].(map[string]any)["default_view_timeout_ms"] = 5000
		if _, err := invoke(t.Context(), "initialize", init); err != nil {
			t.Fatal(err)
		}
		_, err = invoke(t.Context(), "view/open", contracts.ViewOpenRequest{
			View: "ext.panels.activity", ViewSession: viewSession,
			Session: &contracts.PanelSessionContext{}, Host: &contracts.PanelHostCapabilities{},
		})
		if !errors.Is(err, context.Canceled) || registered || closes != 1 {
			t.Fatalf("open error = %v, view registered = %t, close calls = %d", err, registered, closes)
		}
	})
}

type recordingTransport struct {
	calls     int
	rawResult json.RawMessage
	handlers  map[string]compozysdk.TransportHandler
}

func (t *recordingTransport) Handle(method string, handler compozysdk.TransportHandler) {
	if t.handlers != nil {
		t.handlers[method] = handler
	}
}

func (t *recordingTransport) Call(_ context.Context, _ string, _ any, result any) error {
	t.calls++
	if result != nil && len(t.rawResult) > 0 {
		if err := json.Unmarshal(t.rawResult, result); err != nil {
			return err
		}
	}
	return nil
}

func (t *recordingTransport) Run(context.Context) error {
	return nil
}

func (t *recordingTransport) Close() error {
	return nil
}

type rpcResponse struct {
	JSONRPC string                         `json:"jsonrpc"`
	ID      int                            `json:"id"`
	Result  json.RawMessage                `json:"result,omitempty"`
	Error   *compozysdk.JSONRPCErrorObject `json:"error,omitempty"`
}

type runtimeHarness struct {
	extensionInput  *io.PipeReader
	daemonWriter    *io.PipeWriter
	daemonReader    *bufio.Reader
	extensionOutput *io.PipeWriter
}

func newRuntimeHarness(t *testing.T) *runtimeHarness {
	t.Helper()

	extensionInput, daemonWriter := io.Pipe()
	daemonReaderPipe, extensionOutput := io.Pipe()
	return &runtimeHarness{
		extensionInput:  extensionInput,
		daemonWriter:    daemonWriter,
		daemonReader:    bufio.NewReader(daemonReaderPipe),
		extensionOutput: extensionOutput,
	}
}

func (h *runtimeHarness) call(t *testing.T, id int, method string, params any) rpcResponse {
	t.Helper()

	frame := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	encoded, err := json.Marshal(frame)
	if err != nil {
		t.Fatalf("json.Marshal(%s) error = %v", method, err)
	}
	if _, err := h.daemonWriter.Write(append(encoded, '\n')); err != nil {
		t.Fatalf("daemon write %s error = %v", method, err)
	}
	line, err := h.daemonReader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("daemon read %s response error = %v", method, err)
	}
	var response rpcResponse
	if err := json.Unmarshal(line, &response); err != nil {
		t.Fatalf("json.Unmarshal(%s response %s) error = %v", method, string(line), err)
	}
	if response.ID != id {
		t.Fatalf("response id = %d, want %d", response.ID, id)
	}
	return response
}

func (h *runtimeHarness) closeInput() error {
	return h.daemonWriter.Close()
}

func initializeParams(name string) map[string]any {
	return map[string]any{
		"protocol_version":            "1",
		"supported_protocol_versions": []string{"1"},
		"compozy_version":             "0.5.0",
		"session_nonce":               "nonce",
		"extension": map[string]any{
			"name":        name,
			"version":     "0.1.0",
			"source_tier": "user",
		},
		"capabilities": map[string]any{
			"provides":                []string{"tool.provider"},
			"granted_permissions":     []string{},
			"granted_resource_kinds":  []string{},
			"granted_resource_scopes": []string{},
		},
		"methods": map[string]any{
			"daemon_requests":    []string{"health_check", "shutdown"},
			"extension_services": []string{"provide_tools", "tools/call"},
		},
		"runtime": map[string]any{
			"health_check_interval_ms": 30000,
			"health_check_timeout_ms":  5000,
			"shutdown_timeout_ms":      10000,
			"default_hook_timeout_ms":  5000,
		},
	}
}

func decodeResult(t *testing.T, raw json.RawMessage, target any) {
	t.Helper()

	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("json.Unmarshal(result %s) error = %v", string(raw), err)
	}
}

func describedPaths(paths ...string) []compozysdk.DescribeResourcePath {
	resources := make([]compozysdk.DescribeResourcePath, 0, len(paths))
	for _, path := range paths {
		resources = append(resources, compozysdk.DescribeResourcePath{Path: path})
	}
	return resources
}

func contains(values []string, want string) bool {
	return slices.Contains(values, want)
}

func writeText(t *testing.T, path string, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("os.WriteFile(%s) error = %v", path, err)
	}
}

func TestStdioRuntimeHeartbeatSource(t *testing.T) {
	t.Parallel()
	t.Run("Should reject kinds that the daemon cannot declare", func(t *testing.T) {
		t.Parallel()
		extension := compozysdk.NewExtension(compozysdk.ExtensionDefinition{Name: "kind-test", Version: "0.1.0"})
		var absent *compozysdk.Extension
		if err := absent.HeartbeatSource("valid", compozysdk.HeartbeatSourceKind{}, nil); err == nil {
			t.Fatal("nil extension accepted")
		}
		if err := extension.HeartbeatSource(
			"valid",
			compozysdk.HeartbeatSourceKind{},
			nil,
		); err == nil ||
			!strings.Contains(err.Error(), "handler") {
			t.Fatalf("nil handler = %v", err)
		}
		for _, kind := range []string{"my.kind", "a/b", "space kind", " issues "} {
			if err := extension.HeartbeatSource(
				kind,
				compozysdk.HeartbeatSourceKind{},
				func(context.Context, compozysdk.HeartbeatSourceRequest) (compozysdk.HeartbeatSourceResult, error) {
					return compozysdk.HeartbeatSourceResult{}, nil
				},
			); err == nil {
				t.Fatalf("accepted %q", kind)
			}
		}
	})
	t.Run("Should describe initialize and poll heartbeat sources", func(t *testing.T) {
		t.Parallel()
		runtime := newRuntimeHarness(t)
		extension := compozysdk.NewExtension(
			compozysdk.ExtensionDefinition{
				Name:       "Go Heartbeat",
				Version:    "0.1.0",
				Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
			},
			compozysdk.WithStdio(runtime.extensionInput, runtime.extensionOutput),
			compozysdk.WithStderr(io.Discard),
		)
		if err := extension.HeartbeatSource(
			"issues",
			compozysdk.HeartbeatSourceKind{Title: "Issues"},
			func(_ context.Context, req compozysdk.HeartbeatSourceRequest) (compozysdk.HeartbeatSourceResult, error) {
				return compozysdk.HeartbeatSourceResult{
					Items: []compozysdk.HeartbeatSourceItem{{Key: "1", Title: req.SourceID}},
					State: req.State,
				}, nil
			},
		); err != nil {
			t.Fatal(err)
		}
		described, err := extension.Describe()
		if err != nil || len(described.HeartbeatSourceKinds) != 1 {
			t.Fatalf("describe=%+v err=%v", described, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- extension.Run(ctx) }()
		t.Cleanup(func() {
			cancel()
			if err := runtime.closeInput(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				t.Error(err)
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("runtime did not stop")
			}
		})
		params := initializeParams("Go Heartbeat")
		params["capabilities"].(map[string]any)["provides"] = []string{"heartbeat.source"}
		params["methods"].(map[string]any)["extension_services"] = []string{"heartbeat/source_poll"}
		init := runtime.call(t, 1, "initialize", params)
		if init.Error != nil {
			t.Fatal(init.Error)
		}
		var initialized compozysdk.InitializeResponse
		decodeResult(t, init.Result, &initialized)
		if err := extension.HeartbeatSource(
			"late",
			compozysdk.HeartbeatSourceKind{},
			nil,
		); err == nil ||
			!strings.Contains(err.Error(), "initialization") {
			t.Fatalf("late registration = %v", err)
		}
		if len(initialized.HeartbeatSourceKinds) != 1 {
			t.Fatalf("initialize=%+v", initialized)
		}
		poll := runtime.call(
			t,
			2,
			"heartbeat/source_poll",
			map[string]any{"kind": "issues", "source_id": "incoming", "state": map[string]int{"cursor": 1}},
		)
		if poll.Error != nil {
			t.Fatal(poll.Error)
		}
		var result compozysdk.HeartbeatSourceResult
		decodeResult(t, poll.Result, &result)
		if len(result.Items) != 1 || result.Items[0].Title != "incoming" || string(result.State) != `{"cursor":1}` {
			t.Fatalf("result=%+v", result)
		}
	})
}

func TestTranscriptComponentDescribe(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, floor, want string
		component         bool
	}{
		{"Should raise the SDK floor for a transcript declaration [UT-048]", "", compozysdk.TranscriptComponentsFloor, true},
		{"Should keep the SDK floor without a transcript declaration [UT-048]", "", compozysdk.MinCompozyVersion, false},
		{"Should keep a higher author floor [UT-048]", "2.1.0", "2.1.0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			definition := compozysdk.ExtensionDefinition{
				Name: "linear", Version: "0.1.0", MinCompozyVersion: tc.floor,
				Subprocess: compozysdk.DescribeSubprocess{Command: "./bin"},
			}
			want := compozysdk.TranscriptComponent{
				ID:    "issue_card",
				Name:  "IssueCard",
				Title: "Issue",
				Args:  []string{"id", "title", "status", "assignee"},
				PropsSchema: json.RawMessage(
					`{"type":"object","required":["id"],"properties":{"assignee":{"type":"string"},"title":{"type":"string"},"id":{"type":"string"},"status":{"type":"string"}}}`,
				),
			}
			if tc.component {
				definition.Resources.Transcript = &compozysdk.TranscriptConfig{
					Components: []compozysdk.TranscriptComponent{want},
				}
			}
			extension := compozysdk.NewExtension(definition)
			if tc.component {
				err := extension.Component(
					"issue_card",
					func(_ context.Context, _ compozysdk.ComponentRenderRequest) (transcript.Block, error) {
						return transcript.NewBlock(transcript.Card(transcript.CardProps{Title: "Issue"})), nil
					},
				)
				if err != nil {
					t.Fatalf("Component() error = %v", err)
				}
			}
			payload, err := extension.Describe()
			if err != nil || payload.SDK.MinCompozyVersion != tc.want {
				t.Fatalf("Describe() floor = %q, error = %v; want %q", payload.SDK.MinCompozyVersion, err, tc.want)
			}
			if tc.component {
				if !reflect.DeepEqual(payload.Resources.Transcript.Components, []compozysdk.TranscriptComponent{want}) {
					t.Fatalf(
						"Describe() component descriptors = %#v, want %#v [UT-046]",
						payload.Resources.Transcript,
						want,
					)
				}
				if !slices.Contains(payload.Provides, compozysdk.CapabilityProvideTranscriptComponentProvider) ||
					!slices.Contains(extension.GetImplementedMethods(), "component/render") {
					t.Fatalf(
						"Describe() provides = %v, implemented methods = %v",
						payload.Provides,
						extension.GetImplementedMethods(),
					)
				}
			}
		})
	}
}
