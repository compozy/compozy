package builtin

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func assertPromptOriginOutputSchemas(t *testing.T, descriptors map[toolspkg.ToolID]toolspkg.Descriptor) {
	t.Helper()
	for _, id := range []toolspkg.ToolID{
		toolspkg.ToolIDSessionInputsList, toolspkg.ToolIDSessionInputsClear,
		toolspkg.ToolIDSessionInputReplace, toolspkg.ToolIDSessionDescribe,
	} {
		t.Run(id.String(), func(t *testing.T) {
			t.Parallel()
			descriptor := descriptors[id]
			raw := promptOriginOutputSchema(t, descriptor)
			compiled := compileNativeSchema(t, descriptor, raw, "prompt-origin")

			for _, origin := range []contract.PromptOriginMeta{
				{Kind: acp.PromptOriginKindSession, SessionID: "sender", Hop: acp.MaxSessionMessageHops},
				{Kind: acp.PromptOriginKindExtension, Provenance: "extension:swarm"},
				{Kind: acp.PromptOriginKindOperator},
				{Kind: acp.PromptOriginKindComponent, Provenance: "component:ext.fixture.issue_card", TitleAtSend: "Fixture issue"},
				{Kind: acp.PromptOriginKindSession, SessionID: "sender", Hop: 1, TitleAtSend: "User scope sender"},
			} {
				wire, err := json.Marshal(&origin)
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := jsonschema.UnmarshalJSON(bytes.NewReader(wire))
				if err != nil {
					t.Fatal(err)
				}
				if err := compiled.Validate(decoded); err != nil {
					t.Errorf("origin DTO %s violates the native schema: %v", wire, err)
				}
			}
			assertInvalidPromptOrigins(t, compiled)
		})
	}
}

func promptOriginOutputSchema(t *testing.T, descriptor toolspkg.Descriptor) json.RawMessage {
	t.Helper()
	owner := descriptor.ID.String()
	envelope := decodeRawNativeObjectSchema(t, owner, descriptor.OutputSchema)
	var item json.RawMessage
	switch descriptor.ID {
	case toolspkg.ToolIDSessionInputsList, toolspkg.ToolIDSessionInputsClear:
		item = decodeRawNativeObjectSchema(t, owner+" inputs", envelope.Properties["inputs"]).Items
	case toolspkg.ToolIDSessionInputReplace:
		item = envelope.Properties["input"]
	case toolspkg.ToolIDSessionDescribe:
		item = decodeRawNativeObjectSchema(t, owner+" events", envelope.Properties["events"]).Items
	default:
		t.Fatalf("unexpected prompt origin surface %s", owner)
	}
	return decodeRawNativeObjectSchema(t, owner+" item", item).Properties["origin"]
}

func assertInvalidPromptOrigins(t *testing.T, compiled *jsonschema.Schema) {
	t.Helper()
	for _, invalid := range []string{
		`{"kind":"extension","provenance":"extension:swarm","session_id":"sender"}`,
		`{"kind":"extension","provenance":"extension:/private/path"}`,
		`{"kind":"operator","session_id":"sender","workspace_id":"","hop":0}`,
		`{"kind":"operator","session_id":"","workspace_id":"workspace","hop":0}`,
		`{"kind":"operator","workspace_id":"","hop":0}`,
		`{"kind":"operator","session_id":"","hop":0}`,
		`{"kind":"operator","session_id":"","workspace_id":"","hop":1}`,
		`{"kind":"component","title_at_send":"Fixture issue"}`,
		`{"kind":"component","provenance":"session:a"}`,
		`{"kind":"component","provenance":"component:ext.fixture.issue_card","hop":0}`,
		`{"kind":"session","workspace_id":"","hop":1}`,
		`{"kind":"session","session_id":"sender","hop":1}`,
		`{"kind":"session","session_id":"sender","workspace_id":""}`,
		`{"kind":"session","session_id":"sender","workspace_id":"","hop":65}`,
		`{"kind":"session","session_id":"sender","workspace_id":"","hop":1,"provenance":"component:ext.fixture.issue_card"}`,
	} {
		decoded, err := jsonschema.UnmarshalJSON(strings.NewReader(invalid))
		if err != nil {
			t.Fatal(err)
		}
		if err := compiled.Validate(decoded); err == nil {
			t.Errorf("native origin schema accepted invalid input %s", invalid)
		}
	}
}
