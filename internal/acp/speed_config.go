package acp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	acpsdk "github.com/coder/acp-go-sdk"
	speedpkg "github.com/compozy/compozy/internal/speed"
)

const (
	speedConfigCategory           = "model_config"
	normalizedSpeedConfigCategory = "modelconfig"
	speedConfigKey                = "speed"
	// Codex advertises its Fast toggle under a category of its own.
	speedOwnCategory = "speed"
)

type speedConfigMatch struct {
	option    SessionConfigOption
	selection SessionConfigOptionSelection
}

// SupportsSpeed reports whether an unambiguous advertised option accepts the requested speed.
func SupportsSpeed(requested speedpkg.Speed, options []SessionConfigOption) bool {
	option, reason := findSpeedConfigOption(options)
	if reason != "" || option == nil {
		return false
	}
	switch option.Kind {
	case SessionConfigOptionKindBoolean:
		return true
	case SessionConfigOptionKindSelect:
		_, ok := selectSpeedTarget(requested, option.Values)
		return ok
	default:
		return false
	}
}

// CurrentSpeed returns the speed confirmed by the latest unambiguous ACP option.
func CurrentSpeed(options []SessionConfigOption) speedpkg.Speed {
	option, reason := findSpeedConfigOption(options)
	if reason != "" || option == nil {
		return ""
	}
	switch option.Kind {
	case SessionConfigOptionKindBoolean:
		if option.CurrentBool == nil {
			return ""
		}
		if *option.CurrentBool {
			return speedpkg.SpeedFast
		}
		return speedpkg.SpeedNormal
	case SessionConfigOptionKindSelect:
		normalID, fastID, ok := selectSpeedTargets(option.Values)
		if !ok {
			return ""
		}
		if option.CurrentValueID == normalID && hasUniqueOptionValueID(option.Values, normalID) {
			return speedpkg.SpeedNormal
		}
		if option.CurrentValueID == fastID && hasUniqueOptionValueID(option.Values, fastID) {
			return speedpkg.SpeedFast
		}
		return ""
	default:
		return ""
	}
}

// ResolveCurrentSpeed compares a normalized request with the latest provider observation.
func ResolveCurrentSpeed(requested speedpkg.Speed, options []SessionConfigOption) *speedpkg.Resolution {
	resolution := &speedpkg.Resolution{Requested: requested}
	option, reason := findSpeedConfigOption(options)
	if reason != "" || option == nil {
		resolution.Status = speedpkg.ResolutionUnsupported
		resolution.Reason = reason
		return resolution
	}
	var applied bool
	switch option.Kind {
	case SessionConfigOptionKindBoolean:
		wantBool := requested == speedpkg.SpeedFast
		applied = option.CurrentBool != nil && *option.CurrentBool == wantBool
	case SessionConfigOptionKindSelect:
		target, ok := selectSpeedTarget(requested, option.Values)
		if !ok {
			resolution.Status = speedpkg.ResolutionUnsupported
			resolution.Reason = speedpkg.ReasonValueAmbiguous
			return resolution
		}
		applied = option.CurrentValueID == target
	default:
		resolution.Status = speedpkg.ResolutionUnsupported
		resolution.Reason = speedpkg.ReasonValueAmbiguous
		return resolution
	}
	if applied {
		resolution.Status = speedpkg.ResolutionApplied
		return resolution
	}
	resolution.Status = speedpkg.ResolutionRejected
	resolution.Reason = speedpkg.ReasonProviderRejected
	return resolution
}

func (d *Driver) applySessionSpeed(
	ctx context.Context,
	process *AgentProcess,
	requested speedpkg.Speed,
) (bool, error) {
	if requested == "" || ctx == nil || process == nil || process.conn == nil {
		return false, nil
	}
	parsed, err := speedpkg.Parse(string(requested))
	if err != nil {
		return false, err
	}

	options, _ := process.configOptionsSnapshot()
	match, reason := matchSpeedConfig(parsed, options)
	if match == nil {
		process.setSpeedResolution(&speedpkg.Resolution{
			Requested: parsed,
			Status:    speedpkg.ResolutionUnsupported,
			Reason:    reason,
		})
		return false, nil
	}
	if match.alreadyApplied() {
		process.setSpeedResolution(&speedpkg.Resolution{
			Requested: parsed,
			Status:    speedpkg.ResolutionApplied,
		})
		return false, nil
	}

	// The shared confirmation wait covers a provider that publishes the applied
	// speed in a config_option_update after the response.
	apply := func(ctx context.Context) error {
		request, err := match.request(acpsdk.SessionId(process.SessionID))
		if err != nil {
			return fmt.Errorf("acp: build speed config request: %w", err)
		}
		response, err := process.sendControlRequest[acpsdk.SetSessionConfigOptionResponse](ctx,
			acpsdk.AgentMethodSessionSetConfigOption,
			request,
		)
		if err != nil {
			return err
		}
		revision := process.configRevisionAfterResponse()
		process.setConfigOptionsResponse(sessionConfigOptionsFromSDK(response.ConfigOptions), revision)
		return nil
	}
	confirmed := func() bool {
		options, _ := process.configOptionsSnapshot()
		return match.confirmed(options)
	}
	if err := d.applyConfigOption(ctx, process, apply, confirmed); err != nil {
		process.setSpeedResolution(&speedpkg.Resolution{
			Requested: parsed,
			Status:    speedpkg.ResolutionRejected,
			Reason:    speedpkg.ReasonProviderRejected,
		})
		if errors.Is(err, errConfigOptionUnconfirmed) {
			err = fmt.Errorf("provider response did not confirm the requested speed: %w", err)
		}
		return true, rejectedSpeedNegotiation(parsed, match.option.ID, err)
	}
	process.setSpeedResolution(&speedpkg.Resolution{
		Requested: parsed,
		Status:    speedpkg.ResolutionApplied,
	})
	return true, nil
}

func rejectedSpeedNegotiation(requested speedpkg.Speed, optionID string, cause error) error {
	return newNegotiationError(
		NegotiationCodeSpeedRejected,
		speedConfigKey,
		string(requested),
		optionID,
		nil,
		cause,
	)
}

func findSpeedConfigOption(options []SessionConfigOption) (*SessionConfigOption, speedpkg.ResolutionReason) {
	matchIdx := -1
	for i := range options {
		if !isSpeedConfigCandidate(&options[i]) {
			continue
		}
		if matchIdx >= 0 {
			return nil, speedpkg.ReasonCapabilityAmbiguous
		}
		matchIdx = i
	}
	if matchIdx < 0 {
		return nil, speedpkg.ReasonCapabilityAbsent
	}
	option := &options[matchIdx]
	if strings.TrimSpace(option.ID) == "" {
		return nil, speedpkg.ReasonValueAmbiguous
	}
	if countConfigOptionID(options, option.ID) != 1 {
		return nil, speedpkg.ReasonCapabilityAmbiguous
	}
	return option, ""
}

func matchSpeedConfig(
	requested speedpkg.Speed,
	options []SessionConfigOption,
) (*speedConfigMatch, speedpkg.ResolutionReason) {
	option, reason := findSpeedConfigOption(options)
	if reason != "" || option == nil {
		return nil, reason
	}
	switch option.Kind {
	case SessionConfigOptionKindBoolean:
		return &speedConfigMatch{
			option: *option,
			selection: SessionConfigOptionSelection{
				ID:        option.ID,
				BoolValue: new(requested == speedpkg.SpeedFast),
			},
		}, ""
	case SessionConfigOptionKindSelect:
		target, ok := selectSpeedTarget(requested, option.Values)
		if !ok {
			return nil, speedpkg.ReasonValueAmbiguous
		}
		return &speedConfigMatch{
			option: *option,
			selection: SessionConfigOptionSelection{
				ID:      option.ID,
				ValueID: target,
			},
		}, ""
	default:
		return nil, speedpkg.ReasonValueAmbiguous
	}
}

func isSpeedConfigCandidate(option *SessionConfigOption) bool {
	if !isSpeedConfigCategory(option.Category) {
		return false
	}
	return isSpeedToken(option.ID) || isSpeedToken(option.Label)
}

func isSpeedConfigCategory(value string) bool {
	var buf [16]byte
	n, ok, nonASCII := normalizeSpeedTokenASCII(value, &buf)
	if nonASCII {
		category := normalizeSpeedTokenUnicode(value)
		return category == normalizedSpeedConfigCategory || category == speedOwnCategory
	}
	if !ok {
		return false
	}
	switch string(buf[:n]) {
	case normalizedSpeedConfigCategory, speedOwnCategory:
		return true
	default:
		return false
	}
}

func isSpeedToken(value string) bool {
	var buf [16]byte
	n, ok, nonASCII := normalizeSpeedTokenASCII(value, &buf)
	if nonASCII {
		return matchSpeedToken(normalizeSpeedTokenUnicode(value))
	}
	return ok && matchSpeedToken(string(buf[:n]))
}

func matchSpeedToken(normalized string) bool {
	switch normalized {
	case speedConfigKey, string(speedpkg.SpeedFast), "fastmode":
		return true
	default:
		return false
	}
}

func selectSpeedTargets(values []SessionConfigOptionValue) (string, string, bool) {
	var normalID, fastID string
	var normalCount, fastCount int
	for i := range values {
		semantic, ok := classifySpeedValue(&values[i])
		if !ok {
			return "", "", false
		}
		switch semantic {
		case speedpkg.SpeedNormal:
			normalCount++
			if normalCount > 1 {
				return "", "", false
			}
			normalID = strings.TrimSpace(values[i].Value)
		case speedpkg.SpeedFast:
			fastCount++
			if fastCount > 1 {
				return "", "", false
			}
			fastID = strings.TrimSpace(values[i].Value)
		}
	}
	if normalCount != 1 || fastCount != 1 {
		return "", "", false
	}
	return normalID, fastID, true
}

func hasUniqueOptionValueID(values []SessionConfigOptionValue, target string) bool {
	if target == "" {
		return false
	}
	count := 0
	for i := range values {
		if strings.TrimSpace(values[i].Value) == target {
			count++
			if count > 1 {
				return false
			}
		}
	}
	return count == 1
}

func selectSpeedTarget(
	requested speedpkg.Speed,
	values []SessionConfigOptionValue,
) (string, bool) {
	normalID, fastID, ok := selectSpeedTargets(values)
	if !ok {
		return "", false
	}
	var target string
	switch requested {
	case speedpkg.SpeedNormal:
		target = normalID
	case speedpkg.SpeedFast:
		target = fastID
	default:
		return "", false
	}
	return target, hasUniqueOptionValueID(values, target)
}

func classifySpeedValue(value *SessionConfigOptionValue) (speedpkg.Speed, bool) {
	valueSemantic := speedValueSemantic(value.Value)
	labelSemantic := speedValueSemantic(value.Label)
	if valueSemantic != "" && labelSemantic != "" && valueSemantic != labelSemantic {
		return "", false
	}
	if valueSemantic != "" {
		return valueSemantic, true
	}
	return labelSemantic, true
}

func speedValueSemantic(value string) speedpkg.Speed {
	var buf [16]byte
	n, ok, nonASCII := normalizeSpeedTokenASCII(value, &buf)
	if nonASCII {
		return matchSpeedValueSemantic(normalizeSpeedTokenUnicode(value))
	}
	if !ok {
		return ""
	}
	switch string(buf[:n]) {
	case string(speedpkg.SpeedNormal), "standard", sessionConfigValueOff, "disabled", booleanFalseText:
		return speedpkg.SpeedNormal
	case string(speedpkg.SpeedFast), "on", "enabled", booleanTrueText:
		return speedpkg.SpeedFast
	default:
		return ""
	}
}

func matchSpeedValueSemantic(normalized string) speedpkg.Speed {
	switch normalized {
	case string(speedpkg.SpeedNormal), "standard", sessionConfigValueOff, "disabled", booleanFalseText:
		return speedpkg.SpeedNormal
	case string(speedpkg.SpeedFast), "on", "enabled", booleanTrueText:
		return speedpkg.SpeedFast
	default:
		return ""
	}
}

func normalizeSpeedToken(value string) string {
	allCanonicalASCII := true
	for i := range len(value) {
		b := value[i]
		if b >= utf8.RuneSelf {
			return normalizeSpeedTokenUnicode(value)
		}
		if isASCIISpeedSkip(b) || (b >= 'A' && b <= 'Z') {
			allCanonicalASCII = false
		}
	}
	if allCanonicalASCII {
		return value
	}
	var stack [64]byte
	var out []byte
	if len(value) <= len(stack) {
		out = stack[:0]
	} else {
		out = make([]byte, 0, len(value))
	}
	for i := range len(value) {
		b := value[i]
		if isASCIISpeedSkip(b) {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		out = append(out, b)
	}
	return string(out)
}

func normalizeSpeedTokenASCII(value string, buf *[16]byte) (int, bool, bool) {
	n := 0
	for i := range len(value) {
		b := value[i]
		if b >= utf8.RuneSelf {
			return 0, false, true
		}
		if isASCIISpeedSkip(b) {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if n == len(buf) {
			return 0, false, false
		}
		buf[n] = b
		n++
	}
	return n, true, false
}

func isASCIISpeedSkip(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '\f', '\v', '_', '-':
		return true
	default:
		return false
	}
}

func normalizeSpeedTokenUnicode(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '_' || r == '-' {
			return -1
		}
		return unicode.ToLower(r)
	}, strings.TrimSpace(value))
}

func (m speedConfigMatch) alreadyApplied() bool {
	return m.selection.matches(m.option)
}

func (m speedConfigMatch) request(
	sessionID acpsdk.SessionId,
) (acpsdk.SetSessionConfigOptionRequest, error) {
	request, err := m.selection.request(sessionID)
	if err != nil {
		return acpsdk.SetSessionConfigOptionRequest{}, err
	}
	return request, nil
}

func (m speedConfigMatch) confirmed(options []SessionConfigOption) bool {
	option, ok := findConfigOptionByID(options, m.option.ID)
	return ok && m.selection.matches(option)
}
