package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"slices"
	"strings"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/testutil/acpmock"
)

func TestPromptResponseUsagePreservesExplicitZeroTotal(t *testing.T) {
	t.Parallel()

	t.Run("Should retain a zero total when input and output counts are positive", func(t *testing.T) {
		t.Parallel()
		fixture, err := acpmock.ParseFixture([]byte(`{
			"version": 2,
			"agents": [{
				"name": "usage-agent",
				"provider": "claude",
				"turns": [{
					"match": {"turn_source": "user", "user_text": "measure"},
					"steps": [{"kind": "assistant", "text": "measured"}],
					"usage": {"input_tokens": 10, "output_tokens": 2, "total_tokens": 0}
				}]
			}]
		}`))
		if err != nil {
			t.Fatalf("ParseFixture() error = %v", err)
		}

		usage := promptResponseUsage(fixture.Agents[0].Turns[0])
		if usage == nil || usage.TotalTokens != 0 {
			t.Fatalf("promptResponseUsage().TotalTokens = %v, want explicit zero", usage)
		}
		if usage.InputTokens == nil || *usage.InputTokens != 10 ||
			usage.OutputTokens == nil || *usage.OutputTokens != 2 ||
			usage.CachedReadTokens != nil || usage.CachedWriteTokens != nil {
			t.Fatalf("prompt usage = %+v, want the reported counts and no cache counts", usage)
		}
	})

	t.Run("Should distinguish zero cache reads from absent cache writes", func(t *testing.T) {
		t.Parallel()
		usage := promptResponseUsage(acpmock.TurnFixture{Usage: &acpmock.TurnUsage{CacheReadTokens: new(0)}})
		if usage == nil || usage.InputTokens == nil || *usage.InputTokens != 0 ||
			usage.OutputTokens == nil || *usage.OutputTokens != 0 ||
			usage.CachedReadTokens == nil || *usage.CachedReadTokens != 0 || usage.CachedWriteTokens != nil {
			t.Fatalf("prompt usage = %+v, want explicit zero values and no cache write count", usage)
		}
	})
}

func TestExtractPromptTextPreservesAugmentedPromptDiagnostics(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve augmented prompt diagnostics", func(t *testing.T) {
		t.Parallel()

		prompt := "Session instructions\n\n" +
			"User request:\n\n" +
			"<compozy-situation-context>{}</compozy-situation-context>\n\n" +
			"<user-message>\n" +
			"hello alpha\n" +
			"</user-message>"
		blocks := []acpsdk.ContentBlock{
			acpsdk.TextBlock("ignored"),
			acpsdk.TextBlock(prompt),
		}

		if got, want := extractPromptText(blocks), prompt; got != want {
			t.Fatalf("extractPromptText() = %q, want %q", got, want)
		}
	})
}

func TestMockAgentInitializeAdvertisesFixtureCapabilities(t *testing.T) {
	t.Parallel()

	loadUnsupported := false
	tests := []struct {
		name    string
		fixture acpmock.AgentFixture
		want    bool
	}{
		{
			name:    "Should preserve load support for existing fixtures",
			fixture: acpmock.AgentFixture{Name: "default-load"},
			want:    true,
		},
		{
			name:    "Should advertise embedded resources when the fixture enables them",
			fixture: acpmock.AgentFixture{Name: "with-files", EmbeddedContext: true},
			want:    true,
		},
		{
			name:    "Should advertise image input when the fixture enables it",
			fixture: acpmock.AgentFixture{Name: "with-images", PromptImages: true},
			want:    true,
		},
		{
			name: "Should advertise missing load support when the fixture disables it",
			fixture: acpmock.AgentFixture{
				Name:        "no-load",
				LoadSession: &loadUnsupported,
			},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			agent := &mockAgent{agent: tc.fixture}
			response, err := agent.Initialize(t.Context(), acpsdk.InitializeRequest{})
			if err != nil {
				t.Fatalf("Initialize() error = %v", err)
			}
			if got := response.AgentCapabilities.LoadSession; got != tc.want {
				t.Fatalf("Initialize().AgentCapabilities.LoadSession = %v, want %v", got, tc.want)
			}
			if got := response.AgentCapabilities.PromptCapabilities.EmbeddedContext; got != tc.fixture.EmbeddedContext {
				t.Fatalf(
					"Initialize().PromptCapabilities.EmbeddedContext = %v, want %v",
					got,
					tc.fixture.EmbeddedContext,
				)
			}
			if got := response.AgentCapabilities.PromptCapabilities.Image; got != tc.fixture.PromptImages {
				t.Fatalf("Initialize().PromptCapabilities.Image = %v, want %v", got, tc.fixture.PromptImages)
			}
		})
	}
}

func TestExtractPromptTextPreservesAugmentedPromptWithoutNestedMessageMarker(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve augmented prompt without nested message marker", func(t *testing.T) {
		t.Parallel()

		prompt := "Session instructions\n\n" +
			"User request:\n\n" +
			"<compozy-situation-context>{}</compozy-situation-context>\n\n" +
			"hello alpha"
		blocks := []acpsdk.ContentBlock{
			acpsdk.TextBlock(prompt),
		}

		if got, want := extractPromptText(blocks), prompt; got != want {
			t.Fatalf("extractPromptText() = %q, want %q", got, want)
		}
	})
}

func TestMockAgentSelectTurnDoesNotCountUnmatchedPrompts(t *testing.T) {
	t.Parallel()

	t.Run("Should not count unmatched prompts", func(t *testing.T) {
		t.Parallel()

		agent := &mockAgent{
			agent: acpmock.AgentFixture{
				Name: "alpha",
				Turns: []acpmock.TurnFixture{
					{
						Name: "first",
						Match: acpmock.TurnMatch{
							TurnSource: acp.PromptTurnSourceUser,
							UserText:   "first prompt",
						},
					},
					{
						Name: "second",
						Match: acpmock.TurnMatch{
							TurnSource: acp.PromptTurnSourceUser,
							UserText:   "second prompt",
						},
					},
				},
			},
			sessions: map[string]*sessionState{},
		}
		meta := acp.PromptMeta{TurnSource: acp.PromptTurnSourceUser}

		first, promptIndex, err := agent.selectTurn("acp-session-1", "first prompt", meta)
		if err != nil {
			t.Fatalf("selectTurn(first) error = %v", err)
		}
		if first.Name != "first" || promptIndex != 1 {
			t.Fatalf("selectTurn(first) = (%q, %d), want (first, 1)", first.Name, promptIndex)
		}

		_, promptIndex, err = agent.selectTurn("acp-session-1", "extractor internal prompt", meta)
		if err == nil || !strings.Contains(err.Error(), "no turn matched") {
			t.Fatalf("selectTurn(unmatched) error = %v, want no-match error", err)
		}
		if promptIndex != 2 {
			t.Fatalf("selectTurn(unmatched) prompt index = %d, want 2", promptIndex)
		}

		second, promptIndex, err := agent.selectTurn("acp-session-1", "second prompt", meta)
		if err != nil {
			t.Fatalf("selectTurn(second) error = %v", err)
		}
		if second.Name != "second" || promptIndex != 2 {
			t.Fatalf("selectTurn(second) = (%q, %d), want (second, 2)", second.Name, promptIndex)
		}
	})
}

func TestStopReasonMapsCompleteACPVocabulary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want acpsdk.StopReason
	}{
		{name: "Should default an empty reason to end turn", want: acpsdk.StopReasonEndTurn},
		{name: "Should map end turn", raw: string(acpsdk.StopReasonEndTurn), want: acpsdk.StopReasonEndTurn},
		{name: "Should map max tokens", raw: string(acpsdk.StopReasonMaxTokens), want: acpsdk.StopReasonMaxTokens},
		{
			name: "Should map max turn requests", raw: string(acpsdk.StopReasonMaxTurnRequests),
			want: acpsdk.StopReasonMaxTurnRequests,
		},
		{name: "Should map refusal", raw: string(acpsdk.StopReasonRefusal), want: acpsdk.StopReasonRefusal},
		{
			name: "Should map canceled ACP spelling",
			raw:  string(acpsdk.StopReasonCancelled),
			want: acpsdk.StopReasonCancelled,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := stopReason(tt.raw); got != tt.want {
				t.Fatalf("stopReason(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

func TestMockAgentSessionConfigOptions(t *testing.T) {
	t.Parallel()

	t.Run("Should update current select values", func(t *testing.T) {
		t.Parallel()

		diagnosticsPath := filepath.Join(t.TempDir(), "config-options.jsonl")
		agent := &mockAgent{
			agent:           acpmock.AgentFixture{Name: "config-options"},
			diagnosticsPath: diagnosticsPath,
			configTemplate: sessionConfigOptionsFromFixture([]acpmock.SessionConfigOptionFixture{
				{
					ID:       "model",
					Name:     "Model",
					Category: "model_config",
					Current:  "qa-browser-model",
					Values: []acpmock.SessionConfigOptionValueFixture{
						{Value: "qa-browser-model", Label: "QA Browser Model"},
						{Value: "qa-browser-model-alt", Label: "QA Browser Model Alt"},
					},
				},
			}),
			sessions: map[string]*sessionState{},
		}
		session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}
		if session.ConfigOptions[0].Select.Category == nil ||
			*session.ConfigOptions[0].Select.Category != acpsdk.SessionConfigOptionCategory("model_config") {
			t.Fatalf("config option category = %#v, want model_config", session.ConfigOptions[0].Select.Category)
		}

		response, err := agent.SetSessionConfigOption(
			t.Context(),
			acpsdk.SetSessionConfigOptionRequest{
				ValueId: &acpsdk.SetSessionConfigOptionValueId{
					SessionId: session.SessionId,
					ConfigId:  acpsdk.SessionConfigId("model"),
					Value:     acpsdk.SessionConfigValueId("qa-browser-model-alt"),
				},
			},
		)
		if err != nil {
			t.Fatalf("SetSessionConfigOption() error = %v", err)
		}
		if got, want := response.ConfigOptions[0].Select.CurrentValue, acpsdk.SessionConfigValueId(
			"qa-browser-model-alt",
		); got != want {
			t.Fatalf("CurrentValue = %q, want %q", got, want)
		}
		records, err := acpmock.ReadDiagnostics(diagnosticsPath)
		if err != nil {
			t.Fatalf("ReadDiagnostics() error = %v", err)
		}
		protocol := acpmock.ProtocolDiagnostics(records)
		if len(protocol) != 1 ||
			protocol[0].ProtocolMethod != acpsdk.AgentMethodSessionSetConfigOption ||
			protocol[0].ConfigOptionID != "model" ||
			protocol[0].ConfigOptionValue != "qa-browser-model-alt" {
			t.Fatalf("protocol diagnostics = %#v, want model set_config_option record", protocol)
		}

		_, err = agent.SetSessionConfigOption(
			t.Context(),
			acpsdk.SetSessionConfigOptionRequest{
				ValueId: &acpsdk.SetSessionConfigOptionValueId{
					SessionId: session.SessionId,
					ConfigId:  acpsdk.SessionConfigId("model"),
					Value:     acpsdk.SessionConfigValueId("missing-model"),
				},
			},
		)
		if err == nil || !strings.Contains(err.Error(), "is not available") {
			t.Fatalf("SetSessionConfigOption(missing) error = %v, want unavailable value", err)
		}
	})

	t.Run("Should keep config options scoped to each session", func(t *testing.T) {
		t.Parallel()

		agent := &mockAgent{
			configTemplate: sessionConfigOptionsFromFixture([]acpmock.SessionConfigOptionFixture{
				{
					ID:      "model",
					Name:    "Model",
					Current: "qa-browser-model",
					Values: []acpmock.SessionConfigOptionValueFixture{
						{Value: "qa-browser-model", Label: "QA Browser Model"},
						{Value: "qa-browser-model-alt", Label: "QA Browser Model Alt"},
					},
				},
			}),
			sessions: map[string]*sessionState{},
		}

		first, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession(first) error = %v", err)
		}
		second, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession(second) error = %v", err)
		}

		response, err := agent.SetSessionConfigOption(
			t.Context(),
			acpsdk.SetSessionConfigOptionRequest{
				ValueId: &acpsdk.SetSessionConfigOptionValueId{
					SessionId: first.SessionId,
					ConfigId:  acpsdk.SessionConfigId("model"),
					Value:     acpsdk.SessionConfigValueId("qa-browser-model-alt"),
				},
			},
		)
		if err != nil {
			t.Fatalf("SetSessionConfigOption(first) error = %v", err)
		}
		if got, want := response.ConfigOptions[0].Select.CurrentValue, acpsdk.SessionConfigValueId(
			"qa-browser-model-alt",
		); got != want {
			t.Fatalf("first CurrentValue = %q, want %q", got, want)
		}

		resumedFirst, err := agent.ResumeSession(
			t.Context(),
			acpsdk.ResumeSessionRequest{SessionId: first.SessionId},
		)
		if err != nil {
			t.Fatalf("ResumeSession(first) error = %v", err)
		}
		if got, want := resumedFirst.ConfigOptions[0].Select.CurrentValue, acpsdk.SessionConfigValueId(
			"qa-browser-model-alt",
		); got != want {
			t.Fatalf("resumed first CurrentValue = %q, want %q", got, want)
		}

		loadedSecond, err := agent.LoadSession(
			t.Context(),
			acpsdk.LoadSessionRequest{SessionId: second.SessionId},
		)
		if err != nil {
			t.Fatalf("LoadSession(second) error = %v", err)
		}
		if got, want := loadedSecond.ConfigOptions[0].Select.CurrentValue, acpsdk.SessionConfigValueId(
			"qa-browser-model",
		); got != want {
			t.Fatalf("loaded second CurrentValue = %q, want %q", got, want)
		}
	})

	t.Run("Should reannounce per-model config options after a selection", func(t *testing.T) {
		t.Parallel()

		models := []acpmock.SessionConfigOptionValueFixture{
			{Value: "qa-argon", Label: "QA Argon"},
			{Value: "qa-hydrogen", Label: "QA Hydrogen"},
		}
		levels := func(values ...string) []acpmock.SessionConfigOptionValueFixture {
			result := make([]acpmock.SessionConfigOptionValueFixture, 0, len(values))
			for _, value := range values {
				result = append(result, acpmock.SessionConfigOptionValueFixture{Value: value})
			}
			return result
		}
		optionSet := func(
			currentModel string,
			thoughts []acpmock.SessionConfigOptionValueFixture,
		) []acpmock.SessionConfigOptionFixture {
			modelValues := make([]acpmock.SessionConfigOptionValueFixture, len(models))
			copy(modelValues, models)
			return []acpmock.SessionConfigOptionFixture{
				{
					ID: "model", Name: "Model", Category: "model", Current: currentModel,
					Values: modelValues,
				},
				{
					ID: "thought_level", Name: "Thinking", Category: "thought_level", Current: "medium",
					Values: thoughts,
				},
			}
		}
		argonLevels := levels("low", "medium", "high")
		hydrogenLevels := levels("low", "medium", "high", "xhigh")
		models[0].WhenSelected = optionSet("qa-argon", argonLevels)
		models[1].WhenSelected = optionSet("qa-hydrogen", hydrogenLevels)
		base := optionSet("qa-argon", argonLevels)

		agent := &mockAgent{
			agent:            acpmock.AgentFixture{Name: "per-model-options"},
			configTemplate:   sessionConfigOptionsFromFixture(base),
			configReannounce: acpmock.ConfigReannouncementIndex(base),
			diagnosticsPath:  filepath.Join(t.TempDir(), "config-options.jsonl"),
			sessions:         map[string]*sessionState{},
		}
		session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}
		if got := thoughtLevelValues(session.ConfigOptions); !slices.Equal(
			got,
			[]string{"low", "medium", "high"},
		) {
			t.Fatalf("initial thought_level values = %#v, want the three-level model", got)
		}

		selectValue := func(configID string, value string) acpsdk.SetSessionConfigOptionResponse {
			t.Helper()
			response, selectErr := agent.SetSessionConfigOption(
				t.Context(),
				acpsdk.SetSessionConfigOptionRequest{
					ValueId: &acpsdk.SetSessionConfigOptionValueId{
						SessionId: session.SessionId,
						ConfigId:  acpsdk.SessionConfigId(configID),
						Value:     acpsdk.SessionConfigValueId(value),
					},
				},
			)
			if selectErr != nil {
				t.Fatalf("SetSessionConfigOption(%s=%s) error = %v", configID, value, selectErr)
			}
			return response
		}

		hydrogen := selectValue("model", "qa-hydrogen")
		if got, want := hydrogen.ConfigOptions[0].Select.CurrentValue,
			acpsdk.SessionConfigValueId("qa-hydrogen"); got != want {
			t.Fatalf("reannounced model = %q, want %q", got, want)
		}
		if got := thoughtLevelValues(hydrogen.ConfigOptions); !slices.Equal(
			got,
			[]string{"low", "medium", "high", "xhigh"},
		) {
			t.Fatalf("Hydrogen thought_level values = %#v, want the four-level model", got)
		}
		effort := selectValue("thought_level", "xhigh")
		if got, want := effort.ConfigOptions[1].Select.CurrentValue,
			acpsdk.SessionConfigValueId("xhigh"); got != want {
			t.Fatalf("thought_level current = %q, want %q", got, want)
		}

		argon := selectValue("model", "qa-argon")
		if got := thoughtLevelValues(argon.ConfigOptions); !slices.Equal(
			got,
			[]string{"low", "medium", "high"},
		) {
			t.Fatalf("Argon thought_level values = %#v, want the three-level model", got)
		}
		if slices.Contains(thoughtLevelValues(argon.ConfigOptions), "xhigh") {
			t.Fatalf("Argon thought_level values = %#v, want no xhigh", thoughtLevelValues(argon.ConfigOptions))
		}
	})

	// A reannounced set carries its own reject_set rules: the scripted failure applies once
	// the replacement that advertises the value is active, and the selection stays unchanged.
	t.Run("Should reject a reannounced value scripted with reject_set", func(t *testing.T) {
		t.Parallel()

		models := fixtureValues("qa-argon", "qa-hydrogen")
		hydrogenLevels := fixtureValues("low", "medium", "xhigh")
		hydrogenLevels[2].RejectSet = true
		models[1].WhenSelected = []acpmock.SessionConfigOptionFixture{
			{ID: "model", Name: "Model", Current: "qa-hydrogen", Values: fixtureValues("qa-argon", "qa-hydrogen")},
			{ID: "thought_level", Name: "Thinking", Current: "medium", Values: hydrogenLevels},
		}
		base := []acpmock.SessionConfigOptionFixture{
			{ID: "model", Name: "Model", Current: "qa-argon", Values: models},
			{ID: "thought_level", Name: "Thinking", Current: "medium", Values: fixtureValues("low", "medium")},
		}
		agent := &mockAgent{
			agent:            acpmock.AgentFixture{Name: "nested-reject", ConfigOptions: base},
			configTemplate:   sessionConfigOptionsFromFixture(base),
			configReannounce: acpmock.ConfigReannouncementIndex(base),
			diagnosticsPath:  filepath.Join(t.TempDir(), "config-options.jsonl"),
			sessions:         map[string]*sessionState{},
		}
		session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}
		selectValue := func(configID string, value string) (acpsdk.SetSessionConfigOptionResponse, error) {
			return agent.SetSessionConfigOption(
				t.Context(),
				acpsdk.SetSessionConfigOptionRequest{
					ValueId: &acpsdk.SetSessionConfigOptionValueId{
						SessionId: session.SessionId,
						ConfigId:  acpsdk.SessionConfigId(configID),
						Value:     acpsdk.SessionConfigValueId(value),
					},
				},
			)
		}

		hydrogen, err := selectValue("model", "qa-hydrogen")
		if err != nil {
			t.Fatalf("SetSessionConfigOption(model=qa-hydrogen) error = %v", err)
		}
		if got := thoughtLevelValues(hydrogen.ConfigOptions); !slices.Equal(got, []string{"low", "medium", "xhigh"}) {
			t.Fatalf("Hydrogen thought_level values = %#v, want the reannounced xhigh", got)
		}
		if _, err := selectValue("thought_level", "xhigh"); err == nil ||
			!strings.Contains(err.Error(), "rejected by fixture") {
			t.Fatalf("SetSessionConfigOption(thought_level=xhigh) error = %v, want the scripted rejection", err)
		}
		for _, option := range agent.sessionConfigOptions(string(session.SessionId)) {
			if option.Select != nil && string(option.Select.Id) == "thought_level" &&
				option.Select.CurrentValue != acpsdk.SessionConfigValueId("medium") {
				t.Fatalf("thought_level current = %q, want medium kept after the rejection",
					option.Select.CurrentValue)
			}
		}
		if _, err := selectValue("thought_level", "low"); err != nil {
			t.Fatalf("SetSessionConfigOption(thought_level=low) error = %v, want accepted", err)
		}
	})

	// A value advertised by two branches reannounces the replacement of the branch that is
	// active, not another branch's definition of the same option id and value.
	t.Run("Should reannounce the active branch replacement for a shared value", func(t *testing.T) {
		t.Parallel()

		branch := func(levels ...string) []acpmock.SessionConfigOptionFixture {
			models := fixtureValues("qa-argon", "qa-hydrogen")
			models[1].WhenSelected = []acpmock.SessionConfigOptionFixture{
				{ID: "thought_level", Name: "Thinking", Current: "low", Values: fixtureValues(levels...)},
			}
			return []acpmock.SessionConfigOptionFixture{
				{ID: "model", Name: "Model", Current: "qa-argon", Values: models},
			}
		}
		modes := fixtureValues("branch-a", "branch-b")
		modes[0].WhenSelected = branch("low", "high")
		modes[1].WhenSelected = branch("low", "high", "xhigh")
		base := []acpmock.SessionConfigOptionFixture{
			{ID: "mode", Name: "Mode", Current: "branch-a", Values: modes},
		}
		agent := &mockAgent{
			agent:            acpmock.AgentFixture{Name: "shared-value", ConfigOptions: base},
			configTemplate:   sessionConfigOptionsFromFixture(base),
			configReannounce: acpmock.ConfigReannouncementIndex(base),
			diagnosticsPath:  filepath.Join(t.TempDir(), "config-options.jsonl"),
			sessions:         map[string]*sessionState{},
		}
		for _, tc := range []struct {
			mode string
			want []string
		}{
			{mode: "branch-a", want: []string{"low", "high"}},
			{mode: "branch-b", want: []string{"low", "high", "xhigh"}},
		} {
			session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
			if err != nil {
				t.Fatalf("NewSession(%s) error = %v", tc.mode, err)
			}
			var hydrogen acpsdk.SetSessionConfigOptionResponse
			for _, selection := range [][2]string{{"mode", tc.mode}, {"model", "qa-hydrogen"}} {
				hydrogen, err = agent.SetSessionConfigOption(
					t.Context(),
					acpsdk.SetSessionConfigOptionRequest{
						ValueId: &acpsdk.SetSessionConfigOptionValueId{
							SessionId: session.SessionId,
							ConfigId:  acpsdk.SessionConfigId(selection[0]),
							Value:     acpsdk.SessionConfigValueId(selection[1]),
						},
					},
				)
				if err != nil {
					t.Fatalf("SetSessionConfigOption(%s=%s) error = %v", selection[0], selection[1], err)
				}
			}
			if got := thoughtLevelValues(hydrogen.ConfigOptions); !slices.Equal(got, tc.want) {
				t.Fatalf("%s Hydrogen thought_level values = %#v, want %#v", tc.mode, got, tc.want)
			}
		}
	})

	// An explicit empty when_selected replaces the advertised controls with none, while an
	// omitted one keeps the current set.
	t.Run("Should advertise no controls after an explicit empty reannouncement", func(t *testing.T) {
		t.Parallel()

		models := fixtureValues("qa-argon", "qa-bare")
		models[1].WhenSelected = []acpmock.SessionConfigOptionFixture{}
		base := []acpmock.SessionConfigOptionFixture{
			{ID: "model", Name: "Model", Current: "qa-argon", Values: models},
		}
		agent := &mockAgent{
			agent:            acpmock.AgentFixture{Name: "empty-reannounce", ConfigOptions: base},
			configTemplate:   sessionConfigOptionsFromFixture(base),
			configReannounce: acpmock.ConfigReannouncementIndex(base),
			diagnosticsPath:  filepath.Join(t.TempDir(), "config-options.jsonl"),
			sessions:         map[string]*sessionState{},
		}
		session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}
		selectValue := func(value string) acpsdk.SetSessionConfigOptionResponse {
			t.Helper()
			response, selectErr := agent.SetSessionConfigOption(
				t.Context(),
				acpsdk.SetSessionConfigOptionRequest{
					ValueId: &acpsdk.SetSessionConfigOptionValueId{
						SessionId: session.SessionId,
						ConfigId:  acpsdk.SessionConfigId("model"),
						Value:     acpsdk.SessionConfigValueId(value),
					},
				},
			)
			if selectErr != nil {
				t.Fatalf("SetSessionConfigOption(model=%s) error = %v", value, selectErr)
			}
			return response
		}

		argon := selectValue("qa-argon")
		if len(argon.ConfigOptions) != 1 || argon.ConfigOptions[0].Select == nil ||
			argon.ConfigOptions[0].Select.CurrentValue != acpsdk.SessionConfigValueId("qa-argon") {
			t.Fatalf("omitted reannouncement options = %#v, want the advertised model control", argon.ConfigOptions)
		}
		bare := selectValue("qa-bare")
		if bare.ConfigOptions == nil || len(bare.ConfigOptions) != 0 {
			t.Fatalf("explicit empty reannouncement options = %#v, want an empty set", bare.ConfigOptions)
		}
		encoded, err := json.Marshal(bare)
		if err != nil {
			t.Fatalf("json.Marshal(response) error = %v", err)
		}
		if !strings.Contains(string(encoded), `"configOptions":[]`) {
			t.Fatalf("encoded response = %s, want an empty configOptions list", encoded)
		}
	})

	// The AGY browser journey runs under the AGY agent's approve-all policy, so startup
	// selects the advertised unrestricted `auto` mode before the model; each model
	// replacement set must keep it instead of resetting to the advertised default.
	t.Run("Should keep the AGY auto mode through the browser fixture model sets", func(t *testing.T) {
		t.Parallel()

		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browser_session_lifecycle_fixture.json"))
		if err != nil {
			t.Fatalf("read browser fixture: %v", err)
		}
		fixture, err := acpmock.ParseFixture(raw)
		if err != nil {
			t.Fatalf("ParseFixture() error = %v", err)
		}
		var agy *acpmock.AgentFixture
		for idx := range fixture.Agents {
			if fixture.Agents[idx].Name == "browser-agy-native-agent" {
				agy = &fixture.Agents[idx]
			}
		}
		if agy == nil {
			t.Fatal("fixture has no browser-agy-native-agent")
		}
		if agy.Permissions != "approve-all" {
			t.Fatalf("browser-agy-native-agent permissions = %q, want approve-all", agy.Permissions)
		}

		agent := &mockAgent{
			agent:            *agy,
			configTemplate:   sessionConfigOptionsFromFixture(agy.ConfigOptions),
			configReannounce: acpmock.ConfigReannouncementIndex(agy.ConfigOptions),
			diagnosticsPath:  filepath.Join(t.TempDir(), "config-options.jsonl"),
			sessions:         map[string]*sessionState{},
		}
		session, err := agent.NewSession(t.Context(), acpsdk.NewSessionRequest{})
		if err != nil {
			t.Fatalf("NewSession() error = %v", err)
		}

		current := func(options []acpsdk.SessionConfigOption, configID string) string {
			for _, option := range options {
				if option.Select != nil && string(option.Select.Id) == configID {
					return string(option.Select.CurrentValue)
				}
			}
			return ""
		}
		selectValue := func(configID string, value string) acpsdk.SetSessionConfigOptionResponse {
			t.Helper()
			response, selectErr := agent.SetSessionConfigOption(
				t.Context(),
				acpsdk.SetSessionConfigOptionRequest{
					ValueId: &acpsdk.SetSessionConfigOptionValueId{
						SessionId: session.SessionId,
						ConfigId:  acpsdk.SessionConfigId(configID),
						Value:     acpsdk.SessionConfigValueId(value),
					},
				},
			)
			if selectErr != nil {
				t.Fatalf("SetSessionConfigOption(%s=%s) error = %v", configID, value, selectErr)
			}
			return response
		}

		if got := current(session.ConfigOptions, "mode"); got != "default" {
			t.Fatalf("advertised mode current = %q, want default", got)
		}
		auto := selectValue("mode", "auto")
		if got := current(auto.ConfigOptions, "mode"); got != "auto" {
			t.Fatalf("mode current after selection = %q, want auto", got)
		}

		hydrogen := selectValue("model", "gemini-4-hydrogen")
		if got := current(hydrogen.ConfigOptions, "mode"); got != "auto" {
			t.Fatalf("Hydrogen mode current = %q, want auto preserved", got)
		}
		if got := thoughtLevelValues(hydrogen.ConfigOptions); !slices.Equal(
			got,
			[]string{"low", "medium", "high", "xhigh"},
		) {
			t.Fatalf("Hydrogen thought_level values = %#v, want four levels", got)
		}

		argon := selectValue("model", "gemini-4-argon")
		if got := current(argon.ConfigOptions, "mode"); got != "auto" {
			t.Fatalf("Argon mode current = %q, want auto preserved", got)
		}
		if got := thoughtLevelValues(argon.ConfigOptions); !slices.Equal(
			got,
			[]string{"low", "medium", "high"},
		) {
			t.Fatalf("Argon thought_level values = %#v, want three levels", got)
		}
	})
}

func fixtureValues(values ...string) []acpmock.SessionConfigOptionValueFixture {
	result := make([]acpmock.SessionConfigOptionValueFixture, 0, len(values))
	for _, value := range values {
		result = append(result, acpmock.SessionConfigOptionValueFixture{Value: value})
	}
	return result
}

func thoughtLevelValues(options []acpsdk.SessionConfigOption) []string {
	for _, option := range options {
		if option.Select == nil || string(option.Select.Id) != "thought_level" ||
			option.Select.Options.Ungrouped == nil {
			continue
		}
		values := make([]string, 0, len(*option.Select.Options.Ungrouped))
		for _, value := range *option.Select.Options.Ungrouped {
			values = append(values, string(value.Value))
		}
		return values
	}
	return nil
}

func TestMockAgentLoadSessionValidation(t *testing.T) {
	t.Parallel()

	t.Run("Should reject empty session id without panicking", func(t *testing.T) {
		t.Parallel()

		agent := &mockAgent{
			sessions: map[string]*sessionState{},
		}
		defer func() {
			if recovered := recover(); recovered != nil {
				t.Fatalf("LoadSession(empty) panic = %v, want validation error", recovered)
			}
		}()

		_, err := agent.LoadSession(t.Context(), acpsdk.LoadSessionRequest{})
		if err == nil || !strings.Contains(err.Error(), "session id is required") {
			t.Fatalf("LoadSession(empty) error = %v, want session id validation", err)
		}
	})
}

func TestMockAgentCommandTerminalCleanup(t *testing.T) {
	t.Run("Should retain a failing command boundary in diagnostics", func(t *testing.T) {
		exitCode := 69
		got := commandDiagnosticsStep(acpmock.Step{
			Command: "/bin/sh", Args: []string{"-c", "compozy spawn"}, ToolCallID: "spawn-boundary",
		}, commandRunResult{
			ExitCode: &exitCode, Output: `{"error":"session not found"}`,
			ObservedError: "spawn failed",
		})
		if got.Kind != acpmock.StepKindCommand || got.Command != "/bin/sh" ||
			len(got.Args) != 2 || got.Args[0] != "-c" || got.Args[1] != "compozy spawn" ||
			got.Error != "spawn failed" || got.ToolCallID != "spawn-boundary" ||
			got.ExitCode == nil || *got.ExitCode != 69 || got.Output != `{"error":"session not found"}` {
			t.Fatalf("command diagnostics = %#v, want exact failing command boundary", got)
		}
	})

	t.Run("Should release terminal with detached context after wait cancellation", func(t *testing.T) {
		conn := &recordingCommandConnection{}
		agent := &mockAgent{conn: conn}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		conn.cancelOnCreate = cancel

		result := agent.runCommandCommand(ctx, acpsdk.SessionId("sess-1"), acpmock.Step{
			Command: "/bin/sh",
			Args:    []string{"-c", "sleep 30"},
		})

		if !conn.releaseCalled {
			t.Fatal("ReleaseTerminal() was not called after terminal creation")
		}
		if conn.releaseContextErr != nil {
			t.Fatalf("ReleaseTerminal() context error = %v, want detached cleanup context", conn.releaseContextErr)
		}
		if !strings.Contains(result.ObservedError, "context canceled") {
			t.Fatalf("ObservedError = %q, want wait cancellation surfaced", result.ObservedError)
		}
	})

	t.Run("Should pass daemon-issued agent identity to the terminal", func(t *testing.T) {
		t.Setenv("COMPOZY_SESSION_ID", "sess-agent")
		t.Setenv("COMPOZY_AGENT", "orchestrator")

		conn := &recordingCommandConnection{}
		agent := &mockAgent{conn: conn}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		conn.cancelOnCreate = cancel

		agent.runCommandCommand(ctx, acpsdk.SessionId("sess-agent"), acpmock.Step{
			Command: "/bin/sh",
			Args:    []string{"-c", "true"},
		})

		want := map[string]string{
			"COMPOZY_SESSION_ID": "sess-agent",
			"COMPOZY_AGENT":      "orchestrator",
		}
		got := make(map[string]string, len(conn.createRequest.Env))
		for _, variable := range conn.createRequest.Env {
			got[variable.Name] = variable.Value
		}
		for name, value := range want {
			if got[name] != value {
				t.Fatalf(
					"CreateTerminal().Env[%q] = %q, want %q; env=%#v",
					name,
					got[name],
					value,
					conn.createRequest.Env,
				)
			}
		}
	})
}

type recordingCommandConnection struct {
	cancelOnCreate    context.CancelFunc
	releaseCalled     bool
	releaseContextErr error
	createRequest     acpsdk.CreateTerminalRequest
	notifications     []acpsdk.SessionNotification
}

func (c *recordingCommandConnection) SessionUpdate(
	_ context.Context,
	notification acpsdk.SessionNotification,
) error {
	c.notifications = append(c.notifications, notification)
	return nil
}

func (c *recordingCommandConnection) RequestPermission(
	context.Context,
	acpsdk.RequestPermissionRequest,
) (acpsdk.RequestPermissionResponse, error) {
	return acpsdk.RequestPermissionResponse{}, nil
}

func (c *recordingCommandConnection) CreateTerminal(
	ctx context.Context,
	request acpsdk.CreateTerminalRequest,
) (acpsdk.CreateTerminalResponse, error) {
	c.createRequest = request
	if c.cancelOnCreate != nil {
		c.cancelOnCreate()
	}
	if err := ctx.Err(); err != nil {
		return acpsdk.CreateTerminalResponse{}, err
	}
	return acpsdk.CreateTerminalResponse{TerminalId: "term-cancel"}, nil
}

func (c *recordingCommandConnection) WaitForTerminalExit(
	ctx context.Context,
	_ acpsdk.WaitForTerminalExitRequest,
) (acpsdk.WaitForTerminalExitResponse, error) {
	return acpsdk.WaitForTerminalExitResponse{}, ctx.Err()
}

func (c *recordingCommandConnection) TerminalOutput(
	context.Context,
	acpsdk.TerminalOutputRequest,
) (acpsdk.TerminalOutputResponse, error) {
	return acpsdk.TerminalOutputResponse{}, nil
}

func (c *recordingCommandConnection) ReleaseTerminal(
	ctx context.Context,
	_ acpsdk.ReleaseTerminalRequest,
) (acpsdk.ReleaseTerminalResponse, error) {
	c.releaseCalled = true
	c.releaseContextErr = ctx.Err()
	if c.releaseContextErr != nil {
		return acpsdk.ReleaseTerminalResponse{}, c.releaseContextErr
	}
	return acpsdk.ReleaseTerminalResponse{}, nil
}
