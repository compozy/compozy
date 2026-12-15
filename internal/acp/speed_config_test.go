package acp

import (
	"encoding/json"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

func TestMatchSpeedConfig(t *testing.T) {
	t.Parallel()

	selectOption := SessionConfigOption{
		ID:             "provider-speed",
		Label:          "Speed",
		Category:       "model_config",
		Kind:           SessionConfigOptionKindSelect,
		CurrentValueID: "standard-tier",
		Values: []SessionConfigOptionValue{
			{Value: "standard-tier", Label: "Standard"},
			{Value: "accelerated-tier", Label: "Enabled"},
			{Value: "balanced-tier", Label: "Balanced"},
		},
	}
	booleanOption := SessionConfigOption{
		ID:          "fast",
		Label:       "Fast Mode",
		Category:    "model_config",
		Kind:        SessionConfigOptionKindBoolean,
		CurrentBool: new(false),
	}

	tests := []struct {
		name       string
		requested  speedpkg.Speed
		options    []SessionConfigOption
		wantTarget string
		wantBool   *bool
		wantReason speedpkg.ResolutionReason
	}{
		{
			name:       "Should match a select option by normalized label and values",
			requested:  speedpkg.SpeedFast,
			options:    []SessionConfigOption{selectOption},
			wantTarget: "accelerated-tier",
		},
		{
			name:      "Should match Codex fast-mode off and on values",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{
				{ID: "fast-mode", Category: "model_config", Kind: SessionConfigOptionKindSelect,
					CurrentValueID: "off", Values: []SessionConfigOptionValue{{Value: "off"}, {Value: "on"}}},
			},
			wantTarget: "on",
		},
		{
			name:      "Should match a boolean speed option",
			requested: speedpkg.SpeedFast,
			options:   []SessionConfigOption{booleanOption},
			wantBool:  new(true),
		},
		{
			name:      "Should reject a missing model config category",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{{
				ID:     "speed",
				Label:  "Speed",
				Kind:   SessionConfigOptionKindSelect,
				Values: selectOption.Values,
			}},
			wantReason: speedpkg.ReasonCapabilityAbsent,
		},
		{
			name:      "Should normalize category and option name tokens",
			requested: speedpkg.SpeedNormal,
			options: []SessionConfigOption{withSpeedOptionIdentity(
				selectOption,
				"provider-toggle",
				" FAST_MODE ",
				" MODEL - CONFIG ",
			)},
			wantTarget: "standard-tier",
		},
		{
			name:      "Should reject multiple speed candidates",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{
				selectOption,
				withSpeedOptionIdentity(selectOption, speedConfigKey, "Speed", speedConfigCategory),
			},
			wantReason: speedpkg.ReasonCapabilityAmbiguous,
		},
		{
			name:      "Should reject a duplicate option ID outside the speed category",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{
				selectOption,
				{
					ID:       "provider-speed",
					Label:    "Quality",
					Category: sessionConfigModeKey,
					Kind:     SessionConfigOptionKindBoolean,
				},
			},
			wantReason: speedpkg.ReasonCapabilityAmbiguous,
		},
		{
			name:      "Should reject a missing normal value",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{withSpeedOptionValues(selectOption,
				SessionConfigOptionValue{Value: "accelerated-tier", Label: "Fast"},
			)},
			wantReason: speedpkg.ReasonValueAmbiguous,
		},
		{
			name:      "Should reject conflicting value signals",
			requested: speedpkg.SpeedFast,
			options: []SessionConfigOption{withSpeedOptionValues(selectOption,
				SessionConfigOptionValue{Value: "normal", Label: "Fast"},
				SessionConfigOptionValue{Value: "fast", Label: "Fast"},
			)},
			wantReason: speedpkg.ReasonValueAmbiguous,
		},
		{
			name:      "Should reject duplicate target value IDs",
			requested: speedpkg.SpeedNormal,
			options: []SessionConfigOption{withSpeedOptionValues(selectOption,
				SessionConfigOptionValue{Value: "normal-tier", Label: "Normal"},
				SessionConfigOptionValue{Value: "fast-tier", Label: "Fast"},
				SessionConfigOptionValue{Value: "normal-tier", Label: "Legacy"},
			)},
			wantReason: speedpkg.ReasonValueAmbiguous,
		},
		{
			name:       "Should reject an empty compatible option ID",
			requested:  speedpkg.SpeedFast,
			options:    []SessionConfigOption{withSpeedOptionIdentity(selectOption, "", "Speed", "model_config")},
			wantReason: speedpkg.ReasonValueAmbiguous,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			match, reason := matchSpeedConfig(test.requested, test.options)
			if test.wantReason != "" {
				if match != nil || reason != test.wantReason {
					t.Fatalf("matchSpeedConfig() = %#v, %q, want nil, %q", match, reason, test.wantReason)
				}
				return
			}
			if match == nil || reason != "" || match.selection.ValueID != test.wantTarget ||
				!equalOptionalBool(match.selection.BoolValue, test.wantBool) {
				t.Fatalf(
					"matchSpeedConfig() = %#v, %q, want value %q bool %#v",
					match,
					reason,
					test.wantTarget,
					test.wantBool,
				)
			}
		})
	}
}

func TestSpeedConfigMatchRequestAndConfirmation(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve a provider downgrade against a delayed configuration response", func(t *testing.T) {
		t.Parallel()
		options := []SessionConfigOption{{
			ID: "fast", Category: "model_config", Kind: SessionConfigOptionKindBoolean, CurrentBool: new(true),
		}}
		process := &AgentProcess{}
		process.setConfigOptions(options)
		process.setSpeedResolution(
			&speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
		)
		response, revision := process.configOptionsSnapshot()
		options[0].CurrentBool = new(false)
		process.setConfigOptions(options)
		process.setConfigOptionsResponse(response, revision)
		process.setSpeedResolution(
			&speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
		)
		caps := process.CapsSnapshot()
		if CurrentSpeed(caps.ConfigOptions) != speedpkg.SpeedNormal ||
			caps.SpeedResolution.Status != speedpkg.ResolutionRejected {
			t.Fatalf("delayed response restored Fast: %#v", caps)
		}
	})

	t.Run("Should invalidate speed when the provider removes the capability", func(t *testing.T) {
		t.Parallel()
		process := &AgentProcess{}
		process.setConfigOptions([]SessionConfigOption{{
			ID: "fast", Category: "model_config", Kind: SessionConfigOptionKindBoolean, CurrentBool: new(true),
		}})
		process.setSpeedResolution(
			&speedpkg.Resolution{Requested: speedpkg.SpeedFast, Status: speedpkg.ResolutionApplied},
		)
		process.setConfigOptions(nil)
		if got := process.CapsSnapshot().SpeedResolution; got.Status != speedpkg.ResolutionUnsupported ||
			got.Reason != speedpkg.ReasonCapabilityAbsent {
			t.Fatalf("resolution = %#v, want unsupported after capability removal", got)
		}
	})

	t.Run("Should build and confirm an exact select value request", func(t *testing.T) {
		t.Parallel()

		option := SessionConfigOption{
			ID:             "provider-speed",
			Label:          "Speed",
			Category:       "model_config",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "normal-tier",
			Values: []SessionConfigOptionValue{
				{Value: "normal-tier", Label: "Normal"},
				{Value: "fast-tier", Label: "Fast"},
			},
		}
		match, reason := matchSpeedConfig(speedpkg.SpeedFast, []SessionConfigOption{option})
		if match == nil || reason != "" {
			t.Fatalf("matchSpeedConfig() = %#v, %q, want supported", match, reason)
		}
		if match.alreadyApplied() {
			t.Fatal("alreadyApplied() = true, want false")
		}

		request, err := match.request(acpsdk.SessionId("session-123"))
		if err != nil {
			t.Fatalf("request() error = %v", err)
		}
		if request.ValueId == nil ||
			request.ValueId.SessionId != "session-123" ||
			request.ValueId.ConfigId != "provider-speed" ||
			request.ValueId.Value != acpsdk.SessionConfigValueId("fast-tier") {
			t.Fatalf("request() = %#v, want select provider-speed=fast-tier", request)
		}
		assertConfigOptionRequestJSON(t, request, "", "fast-tier")

		confirmed := option
		confirmed.CurrentValueID = "fast-tier"
		if !match.confirmed([]SessionConfigOption{confirmed}) {
			t.Fatal("confirmed() = false, want true")
		}
		if match.confirmed([]SessionConfigOption{confirmed, confirmed}) {
			t.Fatal("confirmed(duplicate response) = true, want false")
		}
	})

	t.Run("Should build and confirm a boolean request", func(t *testing.T) {
		t.Parallel()

		option := SessionConfigOption{
			ID:          "fast",
			Label:       "Fast Mode",
			Category:    "model_config",
			Kind:        SessionConfigOptionKindBoolean,
			CurrentBool: new(false),
		}
		match, reason := matchSpeedConfig(speedpkg.SpeedFast, []SessionConfigOption{option})
		if match == nil || reason != "" {
			t.Fatalf("matchSpeedConfig() = %#v, %q, want supported", match, reason)
		}
		if match.alreadyApplied() {
			t.Fatal("alreadyApplied() = true, want false")
		}

		request, err := match.request(acpsdk.SessionId("session-123"))
		if err != nil {
			t.Fatalf("request() error = %v", err)
		}
		if request.Boolean == nil ||
			request.Boolean.SessionId != "session-123" ||
			request.Boolean.ConfigId != "fast" ||
			request.Boolean.Type != "boolean" ||
			request.Boolean.Value != true {
			t.Fatalf("request() = %#v, want boolean fast=true", request)
		}
		assertConfigOptionRequestJSON(t, request, "boolean", true)

		confirmed := option
		confirmed.CurrentBool = new(true)
		if !match.confirmed([]SessionConfigOption{confirmed}) {
			t.Fatal("confirmed() = false, want true")
		}
	})
}

func assertConfigOptionRequestJSON(
	t *testing.T,
	request acpsdk.SetSessionConfigOptionRequest,
	wantType string,
	wantValue any,
) {
	t.Helper()

	data, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("json.Marshal(request) error = %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("json.Unmarshal(request) error = %v", err)
	}
	if gotType, _ := payload["type"].(string); gotType != wantType || payload["value"] != wantValue {
		t.Fatalf("request JSON = %s, want type=%q value=%#v", data, wantType, wantValue)
	}
}

func equalOptionalBool(left *bool, right *bool) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func withSpeedOptionIdentity(
	option SessionConfigOption,
	id string,
	label string,
	category string,
) SessionConfigOption {
	option.ID = id
	option.Label = label
	option.Category = category
	return option
}

func withSpeedOptionValues(
	option SessionConfigOption,
	values ...SessionConfigOptionValue,
) SessionConfigOption {
	option.Values = values
	return option
}

func TestNormalizeSpeedTokenAndHelpers(t *testing.T) {
	t.Parallel()

	t.Run("Should normalize ASCII and Unicode tokens consistently", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			input string
			want  string
		}{
			{input: "model_config", want: "modelconfig"},
			{input: " MODEL - CONFIG ", want: "modelconfig"},
			{input: "fast", want: "fast"},
			{input: "\u00a0FAST_MODE\t", want: "fastmode"},
			{input: "É_FAST", want: "éfast"},
		} {
			if got := normalizeSpeedToken(tc.input); got != tc.want {
				t.Fatalf("normalizeSpeedToken(%q) = %q, want %q", tc.input, got, tc.want)
			}
		}
		if !isSpeedConfigCategory("\u00a0MODEL_CONFIG") {
			t.Fatal("expected Unicode NBSP category to match model_config")
		}
		if !isSpeedToken("\u00a0Fast-Mode") {
			t.Fatal("expected Unicode NBSP token to match fastmode")
		}
		if got := speedValueSemantic("\u00a0Standard"); got != speedpkg.SpeedNormal {
			t.Fatalf("speedValueSemantic(NBSP Standard) = %q, want normal", got)
		}
	})

	t.Run("Should detect CurrentSpeed and SupportsSpeed across select and boolean options", func(t *testing.T) {
		t.Parallel()
		selectOptions := []SessionConfigOption{
			{ID: "model", Category: "model", Kind: SessionConfigOptionKindSelect, CurrentValueID: "claude"},
			{
				ID:             "provider-speed",
				Label:          "Fast Mode",
				Category:       "model_config",
				Kind:           SessionConfigOptionKindSelect,
				CurrentValueID: "fast-tier",
				Values: []SessionConfigOptionValue{
					{Value: "normal-tier", Label: "Standard"},
					{Value: "fast-tier", Label: "Fast"},
				},
			},
		}
		if !SupportsSpeed(speedpkg.SpeedFast, selectOptions) || !SupportsSpeed(speedpkg.SpeedNormal, selectOptions) {
			t.Fatal("expected SupportsSpeed true for select option")
		}
		if got := CurrentSpeed(selectOptions); got != speedpkg.SpeedFast {
			t.Fatalf("CurrentSpeed(select) = %q, want fast", got)
		}
		if got := ResolveCurrentSpeed(speedpkg.SpeedFast, selectOptions); got.Status != speedpkg.ResolutionApplied {
			t.Fatalf("ResolveCurrentSpeed(fast) = %#v, want applied", got)
		}
		if got := ResolveCurrentSpeed(speedpkg.SpeedNormal, selectOptions); got.Status != speedpkg.ResolutionRejected {
			t.Fatalf("ResolveCurrentSpeed(normal) = %#v, want rejected", got)
		}
		// Duplicate target value ID on normal should still allow fast if fast is unique and active.
		dupNormal := []SessionConfigOption{{
			ID:             "speed",
			Category:       "speed",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "fast-tier",
			Values: []SessionConfigOptionValue{
				{Value: "dup", Label: "Normal"},
				{Value: "dup", Label: "Other"},
				{Value: "fast-tier", Label: "Fast"},
			},
		}}
		if SupportsSpeed(speedpkg.SpeedNormal, dupNormal) {
			t.Fatal("expected duplicate normal value ID to be unsupported")
		}
		if !SupportsSpeed(speedpkg.SpeedFast, dupNormal) {
			t.Fatal("expected unique fast value ID to stay supported")
		}
		if got := CurrentSpeed(dupNormal); got != speedpkg.SpeedFast {
			t.Fatalf("CurrentSpeed(dupNormal) = %q, want fast", got)
		}
	})
}

func BenchmarkSpeedConfigHotPaths(b *testing.B) {
	options := []SessionConfigOption{
		{ID: "mode", Category: "mode", Kind: SessionConfigOptionKindSelect, CurrentValueID: "code"},
		{ID: "model", Category: "model", Kind: SessionConfigOptionKindSelect, CurrentValueID: "opus"},
		{
			ID:             "reasoning_effort",
			Category:       "thought_level",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "high",
		},
		{
			ID:             "fast-mode",
			Label:          "Fast Mode",
			Category:       "model_config",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "on",
			Values: []SessionConfigOptionValue{
				{Value: "off", Label: "Standard"},
				{Value: "on", Label: "Fast"},
			},
		},
	}

	b.Run("SupportsSpeed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if !SupportsSpeed(speedpkg.SpeedFast, options) {
				b.Fatal("expected supported")
			}
		}
	})
	b.Run("CurrentSpeed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if CurrentSpeed(options) != speedpkg.SpeedFast {
				b.Fatal("expected fast")
			}
		}
	})
	b.Run("ResolveCurrentSpeed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if ResolveCurrentSpeed(speedpkg.SpeedFast, options).Status != speedpkg.ResolutionApplied {
				b.Fatal("expected applied")
			}
		}
	})
	b.Run("NormalizeSpeedToken", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if normalizeSpeedToken(" MODEL_CONFIG ") != "modelconfig" {
				b.Fatal("unexpected token")
			}
		}
	})
}
