package config

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

const (
	AgentKindOnDemand    = "on_demand"
	AgentKindAlwaysOn    = "always_on"
	agentAvatarGenerated = "generated"
	appearanceAvatarKey  = "avatar"
	appearanceVersionKey = "version"
)

var (
	ErrAgentKindImmutable = errors.New(
		"an agent's kind is fixed at creation; duplicate it to choose another kind",
	)
	ErrAgentKindInvalid = errors.New(
		"agent kind must be on_demand or always_on (stays_on was renamed to always_on in v0.5.1)",
	)
	ErrAgentDisplayNameInvalid = errors.New("display names can have up to 80 characters")
	ErrAgentDescriptionInvalid = errors.New("descriptions can have up to 280 characters")
	ErrAgentAppearanceInvalid  = errors.New(
		"use appearance version 1 and a character, generated face, icon, or emoji. " +
			"Only characters can omit the #rrggbb color. Only always-on agents can have a catalog body. " +
			"Use plate or none for the background of an icon or emoji",
	)
	agentColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func (a AgentDef) EffectiveKind() string {
	if a.Kind == "" {
		return AgentKindOnDemand
	}
	return a.Kind
}

func (a AgentDef) Label() string {
	if label := strings.TrimSpace(a.DisplayName); label != "" {
		return label
	}
	words := strings.FieldsFunc(
		a.Name,
		func(r rune) bool { return r == '-' || r == '_' || r == '.' || unicode.IsSpace(r) },
	)
	for i, word := range words {
		rs := []rune(word)
		rs[0] = unicode.ToUpper(rs[0])
		words[i] = string(rs)
	}
	return strings.Join(words, " ")
}

// CloneAgentAppearance preserves unknown versioned appearance fields without sharing mutable data.
func CloneAgentAppearance(value map[string]any) map[string]any {
	result := maps.Clone(value)
	for key, value := range result {
		result[key] = cloneAppearanceValue(value)
	}
	return result
}

func cloneAppearanceValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return CloneAgentAppearance(v)
	case []any:
		result := make([]any, len(v))
		for i := range v {
			result[i] = cloneAppearanceValue(v[i])
		}
		return result
	default:
		return value
	}
}

// ResolveAppearance preserves each supported part, even when the other part needs a fallback.
func (a AgentDef) ResolveAppearance() (map[string]any, error) {
	resolved := a.resolveAppearance()
	return resolved.look, resolved.diagnostic
}

type resolvedAgentAppearance struct {
	look       map[string]any
	diagnostic error
}

func (a AgentDef) resolveAppearance() resolvedAgentAppearance {
	look := CloneAgentAppearance(a.Appearance)
	body, hasBody := look["body"]
	delete(look, "body")
	// Older generated faces could save an ignored plate.
	if look[appearanceAvatarKey] == agentAvatarGenerated && look["background"] == "plate" {
		delete(look, "background")
	}
	err := validateAgentHead(look, lucideIcons())
	if look == nil || err != nil {
		look = a.defaultAppearance()
	}
	if hasBody && (a.EffectiveKind() != AgentKindAlwaysOn || !validAgentBody(body)) {
		err = ErrAgentAppearanceInvalid
		hasBody = false
	}
	if hasBody {
		look["body"] = body
	} else if a.EffectiveKind() == AgentKindAlwaysOn {
		look["body"] = defaultAgentBody(a.Name)
	}
	return resolvedAgentAppearance{look: look, diagnostic: err}
}

// AppearanceOrDefault returns the resolved parts for callers without a diagnostics channel.
func (a AgentDef) AppearanceOrDefault() map[string]any {
	return a.resolveAppearance().look
}

// The bootstrap General agent's face: a bare icon in the neutral gray built-in agents wear.
const (
	// "icon" names both the avatar kind and the field that holds the icon.
	appearanceIcon        = "icon"
	builtinAgentIconColor = "#8a8f98"
	generalAgentIcon      = "sparkles"
)

func (a AgentDef) defaultAppearance() map[string]any {
	// The bootstrap General agent is written once and never rewritten, so its icon is resolved
	// here rather than stored: an existing install draws it without touching the user's file.
	if a.Name == DefaultAgentName {
		return map[string]any{
			appearanceVersionKey: 1,
			appearanceAvatarKey:  appearanceIcon,
			appearanceIcon:       generalAgentIcon,
			"color":              builtinAgentIconColor,
			"background":         "none",
		}
	}
	return map[string]any{
		appearanceVersionKey: 1, appearanceAvatarKey: agentAvatarGenerated, "seed": a.Name,
		"generation": 1, "color": "#7c5cff",
	}
}

func (a AgentDef) ValidateIdentity() error {
	if utf8.RuneCountInString(strings.TrimSpace(a.DisplayName)) > 80 {
		return ErrAgentDisplayNameInvalid
	}
	if utf8.RuneCountInString(a.Description) > 280 {
		return ErrAgentDescriptionInvalid
	}
	if a.EffectiveKind() != AgentKindOnDemand && a.EffectiveKind() != AgentKindAlwaysOn {
		return ErrAgentKindInvalid
	}
	// Appearance is decoded loosely; read projections diagnose invalid or future values.
	return nil
}

func ValidateAgentAppearance(a map[string]any) error {
	return validateAgentAppearance(a, lucideIcons())
}

// ValidateAgentAppearanceForKind checks new writes after the caller resolves the agent kind.
func ValidateAgentAppearanceForKind(a map[string]any, kind string) error {
	if _, present := a["body"]; present && kind != AgentKindAlwaysOn {
		return ErrAgentAppearanceInvalid
	}
	return ValidateAgentAppearance(a)
}

func validateAgentAppearance(a map[string]any, icons map[string]struct{}) error {
	if body, present := a["body"]; present && !validAgentBody(body) {
		return ErrAgentAppearanceInvalid
	}
	return validateAgentHead(a, icons)
}

func validateAgentHead(a map[string]any, icons map[string]struct{}) error {
	if a == nil {
		return nil
	}
	if !appearanceVersionOne(a[appearanceVersionKey]) {
		return ErrAgentAppearanceInvalid
	}
	if a[appearanceAvatarKey] == agentAvatarCharacter {
		return validateCharacterHead(a)
	}
	color := agentAppearanceString(a["color"])
	if !agentColorPattern.MatchString(color) {
		return ErrAgentAppearanceInvalid
	}
	icon := agentAppearanceString(a["icon"])
	emoji := agentAppearanceString(a["emoji"])
	if icon != "" && emoji != "" || !validAppearanceBackground(a) {
		return ErrAgentAppearanceInvalid
	}
	switch a[appearanceAvatarKey] {
	case agentAvatarGenerated:
		seed := agentAppearanceString(a["seed"])
		if strings.TrimSpace(seed) == "" || !appearanceVersionOne(a["generation"]) || icon != "" || emoji != "" {
			return ErrAgentAppearanceInvalid
		}
	case appearanceIcon:
		if _, found := icons[icon]; !found || emoji != "" {
			return ErrAgentAppearanceInvalid
		}
	case "emoji":
		if !validAgentEmoji(emoji) || icon != "" {
			return ErrAgentAppearanceInvalid
		}
	default:
		return ErrAgentAppearanceInvalid
	}
	return nil
}

// Background choices apply only to symbols.
func validAppearanceBackground(a map[string]any) bool {
	value, ok := a["background"]
	if !ok {
		return true
	}
	switch value {
	case "plate", "none":
		return a[appearanceAvatarKey] == "icon" || a[appearanceAvatarKey] == "emoji"
	default:
		return false
	}
}

func validAgentEmoji(value string) bool {
	if len(value) > 64 || !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) ||
		uniseg.GraphemeClusterCount(value) != 1 {
		return false
	}

	for _, r := range value {
		switch r {
		case 0x20E3, 0x00A9, 0x00AE, 0x3030, 0x303D, 0x3297, 0x3299:
			return true
		}
		for _, bounds := range [][2]rune{
			{0x1F000, 0x1FAFF}, {0x2600, 0x27BF}, {0x2190, 0x21FF},
			{0x2300, 0x23FF}, {0x2B00, 0x2BFF},
		} {
			if r >= bounds[0] && r <= bounds[1] {
				return true
			}
		}
	}

	return false
}

func EqualAgentAppearance(a, b map[string]any) bool {
	left, err := json.Marshal(a, json.Deterministic(true))
	if err != nil {
		return false
	}
	right, err := json.Marshal(b, json.Deterministic(true))
	return err == nil && bytes.Equal(left, right)
}

func appearanceVersionOne(value any) bool {
	switch v := value.(type) {
	case int:
		return v == 1
	case int64:
		return v == 1
	case uint64:
		return v == 1
	case float64:
		return v == 1
	default:
		return false
	}
}

func agentAppearanceString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func validateCharacterHead(a map[string]any) error {
	if AgentCharacterColor(agentAppearanceString(a["character"])) == "" || !validOptionalColor(a) ||
		a["icon"] != nil || a["emoji"] != nil || a["seed"] != nil || a["generation"] != nil ||
		!validAppearanceBackground(a) {
		return ErrAgentAppearanceInvalid
	}
	return nil
}
