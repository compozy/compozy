package agybridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrModelNotFound reports that the requested model or thinking variant does not exist in the proxy.
var ErrModelNotFound = errors.New("agybridge: model not available in provider proxy")

var thinkingSuffixes = []string{
	"minimal",
	"low",
	"medium",
	"high",
	"max",
}

// defaultThinkingOrder chooses a deterministic variant when a collapsed base model is queried
// without a thinking level (for example, countTokens or a default prompt).
var defaultThinkingOrder = []string{
	"medium",
	"high",
	"low",
	"minimal",
	"max",
}

// AdvertisedModels projects raw proxy Antigravity model IDs into the list exposed to agy.
// When the proxy splits one model across multiple thinking-level suffixes (for example
// model-low and model-high), AdvertisedModels collapses them to the base name so agy
// exposes one model with effort controls and the bridge maps the chosen effort back.
func AdvertisedModels(available []string) []string {
	unique := uniqueSortedModels(available)
	if len(unique) == 0 {
		return nil
	}
	exact := make(map[string]struct{}, len(unique))
	for _, id := range unique {
		exact[id] = struct{}{}
	}
	variantsByBase := make(map[string][]string)
	for _, id := range unique {
		if base, _, ok := splitThinkingVariant(id); ok {
			variantsByBase[base] = append(variantsByBase[base], id)
		}
	}
	collapsed := make(map[string]bool)
	for base, variants := range variantsByBase {
		_, hasBase := exact[base]
		if len(variants) >= 2 || hasBase {
			collapsed[base] = true
		}
	}

	seen := make(map[string]struct{}, len(unique))
	advertised := make([]string, 0, len(unique))
	for _, id := range unique {
		target := id
		if base, _, ok := splitThinkingVariant(id); ok && collapsed[base] {
			target = base
		}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}
		advertised = append(advertised, target)
	}
	slices.Sort(advertised)
	return advertised
}

// ResolveModel maps a requested GenAI model ID and optional thinking level onto an exact model ID
// present in available. It never guesses across unrelated model names.
func ResolveModel(requestedModel, thinkingLevel string, available []string) (string, error) {
	requested := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(requestedModel), "models/"))
	if requested == "" {
		return "", fmt.Errorf("%w: model name is required", ErrModelNotFound)
	}
	unique := uniqueSortedModels(available)

	level := normalizeThinkingLevel(thinkingLevel)
	base, hadSuffix := requested, false
	if stripped, _, ok := splitThinkingVariant(requested); ok {
		base, hadSuffix = stripped, true
	}

	if level != "" {
		if matched, ok := lookupThinkingVariant(unique, requested, level); ok {
			return matched, nil
		}
		if hadSuffix {
			if matched, ok := lookupThinkingVariant(unique, base, level); ok {
				return matched, nil
			}
		}
		if matched, ok := lookupAvailableModel(unique, requested); ok {
			return matched, nil
		}
		if hasAnyThinkingVariant(base, unique) {
			return "", fmt.Errorf("%w: %s", ErrModelNotFound, base+"-"+level)
		}
		return "", fmt.Errorf("%w: %s", ErrModelNotFound, requested)
	}

	if matched, ok := lookupAvailableModel(unique, requested); ok {
		return matched, nil
	}
	if !hadSuffix {
		for _, suffix := range defaultThinkingOrder {
			if matched, ok := lookupThinkingVariant(unique, requested, suffix); ok {
				return matched, nil
			}
		}
	}
	return "", fmt.Errorf("%w: %s", ErrModelNotFound, requested)
}

func lookupAvailableModel(unique []string, target string) (string, bool) {
	for _, id := range unique {
		if id == target {
			return id, true
		}
	}
	return "", false
}

func lookupThinkingVariant(unique []string, base, level string) (string, bool) {
	if matched, ok := lookupAvailableModel(unique, base+"-"+level); ok {
		return matched, true
	}
	for _, id := range unique {
		variantBase, variantLevel, ok := splitThinkingVariant(id)
		if ok && variantBase == base && variantLevel == level {
			return id, true
		}
	}
	return "", false
}

func hasAnyThinkingVariant(base string, unique []string) bool {
	for _, id := range unique {
		variantBase, _, ok := splitThinkingVariant(id)
		if ok && variantBase == base {
			return true
		}
	}
	return false
}

func splitThinkingVariant(id string) (base, level string, ok bool) {
	lower := strings.ToLower(id)
	for _, candidate := range thinkingSuffixes {
		marker := "-" + candidate
		if strings.HasSuffix(lower, marker) && len(id) > len(marker) {
			return id[:len(id)-len(marker)], candidate, true
		}
	}
	return id, "", false
}

func normalizeThinkingLevel(raw string) string {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	trimmed = strings.TrimPrefix(trimmed, "thinking_level_")
	switch trimmed {
	case "", "none", "off", "unspecified":
		return ""
	}
	if slices.Contains(thinkingSuffixes, trimmed) {
		return trimmed
	}
	return trimmed
}

func uniqueSortedModels(models []string) []string {
	if len(models) == 0 {
		return nil
	}
	out := make([]string, 0, len(models))
	for _, id := range models {
		trimmed := strings.TrimSpace(id)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func extractThinkingLevel(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var payload struct {
		GenerationConfig struct {
			ThinkingConfig struct {
				ThinkingLevel string `json:"thinkingLevel"`
			} `json:"thinkingConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.GenerationConfig.ThinkingConfig.ThinkingLevel)
}

type genAIModel struct {
	Name                       string   `json:"name"`
	DisplayName                string   `json:"displayName"`
	SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
	Thinking                   bool     `json:"thinking"`
}

func genAIModelsPayload(advertised []string) ([]byte, error) {
	models := make([]genAIModel, 0, len(advertised))
	for _, id := range advertised {
		models = append(models, genAIModel{
			Name:        "models/" + id,
			DisplayName: id,
			SupportedGenerationMethods: []string{
				actionGenerateContent,
				actionStreamGenerateContent,
				actionCountTokens,
			},
			Thinking: true,
		})
	}
	return json.Marshal(struct {
		Models []genAIModel `json:"models"`
	}{Models: models})
}
