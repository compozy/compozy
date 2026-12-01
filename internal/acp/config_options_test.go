package acp

import (
	"errors"
	"slices"
	"testing"

	acpsdk "github.com/coder/acp-go-sdk"
)

func TestSessionConfigOptionsFromSDK(t *testing.T) {
	t.Run("Should convert select boolean and grouped config options", func(t *testing.T) {
		t.Parallel()

		description := "Choose active model"
		booleanDescription := "Enable verbose output"
		modelCategory := acpsdk.SessionConfigOptionCategoryModel
		grouped := acpsdk.SessionConfigSelectOptionsGrouped{
			{
				Group: "frontier",
				Name:  "Frontier",
				Options: []acpsdk.SessionConfigSelectOption{
					{Value: "model-a", Name: "Model A", Description: &description},
				},
			},
		}

		options := sessionConfigOptionsFromSDK([]acpsdk.SessionConfigOption{
			{
				Select: &acpsdk.SessionConfigOptionSelect{
					Id:           "model",
					Name:         "Model",
					Description:  &description,
					Category:     &modelCategory,
					CurrentValue: "model-a",
					Options: acpsdk.SessionConfigSelectOptions{
						Grouped: &grouped,
					},
					Type: "select",
				},
			},
			{
				Boolean: &acpsdk.SessionConfigOptionBoolean{
					Id:           "verbose",
					Name:         "Verbose",
					Description:  &booleanDescription,
					CurrentValue: true,
					Type:         "boolean",
				},
			},
			{
				Select: &acpsdk.SessionConfigOptionSelect{
					Id:   " ",
					Name: "Ignored",
					Type: "select",
				},
			},
		})

		if len(options) != 2 {
			t.Fatalf("sessionConfigOptionsFromSDK() len = %d, want 2: %#v", len(options), options)
		}
		model := options[0]
		if model.ID != "model" || model.Label != "Model" || model.Description != description ||
			model.Category != string(
				modelCategory,
			) || model.Kind != SessionConfigOptionKindSelect || model.CurrentValueID != "model-a" ||
			model.CurrentBool != nil {
			t.Fatalf("model option = %#v", model)
		}
		if len(model.Values) != 1 || model.Values[0].Value != "model-a" ||
			model.Values[0].Description != description || model.Values[0].GroupID != "frontier" ||
			model.Values[0].GroupLabel != "Frontier" {
			t.Fatalf("model values = %#v", model.Values)
		}
		boolean := options[1]
		if boolean.ID != "verbose" || boolean.Kind != SessionConfigOptionKindBoolean || boolean.CurrentBool == nil ||
			!*boolean.CurrentBool || boolean.CurrentValueID != "" || boolean.Description != booleanDescription {
			t.Fatalf("boolean option = %#v", boolean)
		}
	})

	t.Run("Should keep the first occurrence of each select value ID in order", func(t *testing.T) {
		t.Parallel()

		options := acpsdk.SessionConfigSelectOptions{
			Ungrouped: new(acpsdk.SessionConfigSelectOptionsUngrouped{
				{Value: " auto ", Name: "Auto", Description: new("Provider selects the model")},
				{Value: "auto", Name: "Duplicate Auto"},
			}),
			Grouped: new(acpsdk.SessionConfigSelectOptionsGrouped{
				{
					Group: "recommended",
					Name:  "Recommended",
					Options: []acpsdk.SessionConfigSelectOption{
						{Value: "auto", Name: "Grouped Auto"},
						{Value: "model-b", Name: "Model B"},
					},
				},
				{
					Group: "all",
					Name:  "All",
					Options: []acpsdk.SessionConfigSelectOption{
						{Value: "model-a", Name: "Model A"},
						{Value: "model-b", Name: "Duplicate Model B"},
					},
				},
			}),
		}
		want := []SessionConfigOptionValue{
			{Value: "auto", Label: "Auto", Description: "Provider selects the model"},
			{Value: "model-b", Label: "Model B", GroupID: "recommended", GroupLabel: "Recommended"},
			{Value: "model-a", Label: "Model A", GroupID: "all", GroupLabel: "All"},
		}
		if got := sessionConfigValuesFromSDK(options); !slices.Equal(got, want) {
			t.Fatalf("sessionConfigValuesFromSDK() = %#v, want %#v", got, want)
		}
	})

	t.Run("Should return nil for absent options", func(t *testing.T) {
		t.Parallel()

		if got := sessionConfigOptionsFromSDK(nil); got != nil {
			t.Fatalf("sessionConfigOptionsFromSDK(nil) = %#v, want nil", got)
		}
	})

	t.Run("Should find model and reasoning options by standard categories", func(t *testing.T) {
		t.Parallel()

		categoryOptions := []SessionConfigOption{
			{
				ID:       "active_model",
				Category: string(acpsdk.SessionConfigOptionCategoryModel),
				Kind:     SessionConfigOptionKindSelect,
			},
			{
				ID:       "thinking",
				Category: string(acpsdk.SessionConfigOptionCategoryThoughtLevel),
				Kind:     SessionConfigOptionKindSelect,
			},
		}
		model, modelOK := findModelConfigOption(categoryOptions)
		if !modelOK || model.ID != "active_model" {
			t.Fatalf("findModelConfigOption(category) = %#v, %t", model, modelOK)
		}
		reasoning, reasoningOK := findReasoningConfigOption(categoryOptions)
		if !reasoningOK || reasoning.ID != "thinking" {
			t.Fatalf("findReasoningConfigOption(category) = %#v, %t", reasoning, reasoningOK)
		}
	})
}

func TestConfigOptionMatching(t *testing.T) {
	t.Parallel()
	t.Run("Should project only uniquely confirmed selections without changing intent", func(t *testing.T) {
		t.Parallel()
		selections := []SessionConfigOptionSelection{
			{ID: "mode", ValueID: "bypassPermissions"},
			{ID: "context", ValueID: "large"},
			{ID: "duplicate", ValueID: "on"},
			{ID: "thinking", BoolValue: new(true)},
		}
		confirmed := ConfirmedSessionConfigOptionSelections(selections, []SessionConfigOption{
			{ID: "context", Kind: SessionConfigOptionKindSelect, CurrentValueID: "standard"},
			{ID: "duplicate", Kind: SessionConfigOptionKindSelect, CurrentValueID: "on"},
			{ID: "duplicate", Kind: SessionConfigOptionKindSelect, CurrentValueID: "on"},
			{ID: "thinking", Kind: SessionConfigOptionKindBoolean, CurrentBool: new(true)},
		})
		if len(confirmed) != 1 || confirmed[0].ID != "thinking" {
			t.Fatalf("confirmed selections = %#v, want only thinking", confirmed)
		}
		*confirmed[0].BoolValue = false
		if len(selections) != 4 || !*selections[3].BoolValue {
			t.Fatalf("requested selections changed: %#v", selections)
		}
	})

	options := []SessionConfigOption{
		{ID: "verbose", Kind: SessionConfigOptionKindBoolean, CurrentBool: new(true)},
		{
			ID:             "model",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "model-a",
			Values:         []SessionConfigOptionValue{{Value: "model-a"}, {Value: "model-b"}},
		},
		{
			ID:             "effort",
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: "low",
			Values:         []SessionConfigOptionValue{{Value: "low"}, {Value: "high"}},
		},
	}

	t.Run("Should find model and reasoning config options", func(t *testing.T) {
		t.Parallel()

		model, ok := findModelConfigOption(options)
		if !ok || model.ID != "model" {
			t.Fatalf("findModelConfigOption() = %#v, %v", model, ok)
		}
		reasoning, ok := findReasoningConfigOption(options)
		if !ok || reasoning.ID != "effort" {
			t.Fatalf("findReasoningConfigOption() = %#v, %v", reasoning, ok)
		}
	})

	t.Run("Should allow only advertised select option values", func(t *testing.T) {
		t.Parallel()

		model, ok := findModelConfigOption(options)
		if !ok {
			t.Fatal("findModelConfigOption() ok = false, want true")
		}
		if !configOptionAllowsValue(model, "model-b") {
			t.Fatal("configOptionAllowsValue() rejected advertised model")
		}
		if configOptionAllowsValue(model, "model-c") {
			t.Fatal("configOptionAllowsValue() accepted unadvertised model")
		}
		if configOptionAllowsValue(options[0], "true") {
			t.Fatal("configOptionAllowsValue() accepted boolean option as select")
		}
	})

	t.Run("Should require an exact advertised model value", func(t *testing.T) {
		t.Parallel()

		advertised := "grok-4.5[effort=high,fast=true]"
		options := []SessionConfigOption{{
			ID:             "model",
			Kind:           SessionConfigOptionKindSelect,
			Values:         []SessionConfigOptionValue{{Value: advertised}},
			CurrentValueID: advertised,
			Category:       string(acpsdk.SessionConfigOptionCategoryModel),
		}}
		if err := ValidateModelConfigValue(options, advertised); err != nil {
			t.Fatalf("ValidateModelConfigValue(advertised) error = %v", err)
		}
		err := ValidateModelConfigValue(options, "cursor-grok-4.5-high")
		negotiationErr, ok := errors.AsType[*NegotiationError](err)
		if !ok || negotiationErr.Code != NegotiationCodeModelUnavailable {
			t.Fatalf("ValidateModelConfigValue(alias) error = %v, want model_unavailable NegotiationError", err)
		}
	})
}
