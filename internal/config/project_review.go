package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/redact"
	shellquote "github.com/kballard/go-shellquote"
)

func detail(field, value string) ProjectDeclarationDetail {
	return ProjectDeclarationDetail{Field: field, Value: redact.String(value)}
}

// A command argument can contain several shell words, including quoted assignments.
var commandAssignment = regexp.MustCompile(
	`(?:^|[[:space:];&|()])[A-Za-z_][A-Za-z0-9_]*=(?:'[^']*'|"(?:[^"\\]|\\.)*"|\\.|[^[:space:];&|()'"\\])+`,
)

func maskAssignment(match string) string {
	end := strings.Index(match, "=") + 1
	value := match[end:]
	// A command substitution runs code. The operator must see it before approval.
	if strings.Contains(value, "$(") || strings.Contains(value, "`") || strings.HasSuffix(value, "$") {
		return match
	}
	return match[:end] + redact.Marker
}

// Redact each argument before quoting. Quoting first can hide a sensitive flag from the redactor.
func reviewCommandLine(argv []string) string {
	parts := slices.Clone(argv)
	previous := ""
	for i, part := range argv {
		script := previous == "-c" || previous == "-lc"
		previous = part
		if !script && isEnvironmentAssignment(part) {
			name, _, _ := strings.Cut(part, "=")
			parts[i] = name + "=" + redact.Marker
			continue
		}
		parts[i] = commandAssignment.ReplaceAllStringFunc(part, maskAssignment)
	}
	return shellquote.Join(redact.Args(parts)...)
}

func reviewLaunchCommand(command string) string {
	argv, err := SplitCommand(command)
	if err != nil {
		return redact.Marker
	}
	return reviewCommandLine(argv)
}

func reviewBaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return redact.Marker
	}
	u.User = nil
	u.RawQuery, u.ForceQuery = "", false
	u.Fragment, u.RawFragment = "", ""
	return u.String()
}

func projectField[T any](details []ProjectDeclarationDetail, field string, value *T) []ProjectDeclarationDetail {
	if value == nil {
		return details
	}
	return append(details, detail(field, fmt.Sprint(*value)))
}

func providerDetails(p providerOverlay) []ProjectDeclarationDetail {
	var details []ProjectDeclarationDetail
	if p.Command != nil {
		details = append(details, detail("command", reviewLaunchCommand(*p.Command)))
	}
	if p.BaseURL != nil {
		details = append(details, detail("base_url", reviewBaseURL(*p.BaseURL)))
	}
	if p.AuthStatusCmd != nil {
		details = append(details, detail("auth_status_command", reviewLaunchCommand(*p.AuthStatusCmd)))
	}
	if p.AuthLoginCmd != nil {
		details = append(details, detail("auth_login_command", reviewLaunchCommand(*p.AuthLoginCmd)))
	}
	details = projectField(details, "auth_mode", p.AuthMode)
	details = projectField(details, "auth_acp_method", p.AuthACPMethod)
	details = projectField(details, "env_policy", p.EnvPolicy)
	details = projectField(details, "reviewer_mode", p.ReviewerMode)
	details = projectField(details, "harness", p.Harness)
	details = projectField(details, "runtime_provider", p.RuntimeProvider)
	details = projectField(details, "transport", p.Transport)
	details = projectField(details, "runtime_mcp", p.RuntimeMCP)
	details = projectField(details, "home_policy", p.HomePolicy)
	details = projectField(details, "none_security", p.NoneSecurity)
	details = projectField(details, "session_mcp", p.SessionMCP)
	details = projectField(details, "session_mcp_transport", p.SessionMCPTransport)
	if len(p.CredentialSlots) != 0 {
		var names []string
		for _, slot := range p.CredentialSlots {
			if slot.Name != nil {
				names = append(names, *slot.Name)
			}
		}
		slices.Sort(names)
		details = append(details, detail("credential_slots", strings.Join(names, ", ")))
	}
	return append(details, executionDetails(p.SessionEnv)...)
}

func hookDetails(h hooks.HookDecl) []ProjectDeclarationDetail {
	details := []ProjectDeclarationDetail{
		detail("event", string(h.Event)),
		detail("command", reviewCommandLine(append([]string{h.Command}, h.Args...))),
		detail("source", h.Source.String()),
	}
	if h.Mode != "" {
		details = append(details, detail("mode", string(h.Mode)))
	}
	if h.ExecutorKind != "" {
		details = append(details, detail("executor_kind", string(h.ExecutorKind)))
	}
	if h.Timeout != 0 {
		details = append(details, detail("timeout", h.Timeout.String()))
	}
	if h.Required {
		details = append(details, detail("required", "true"))
	}
	details = projectField(details, "enabled", h.Enabled)
	if matcher, err := json.Marshal(h.Matcher); err == nil && string(matcher) != "{}" {
		details = append(details, detail("matcher", string(matcher)))
	}
	names := slices.Sorted(maps.Keys(h.Env))
	names = append(names, slices.Sorted(maps.Keys(h.SecretEnv))...)
	if len(names) > 0 {
		details = append(details, detail("env", strings.Join(names, ", ")))
	}
	return details
}

func optionDetails(options []ACPOptionSelection) []ProjectDeclarationDetail {
	var details []ProjectDeclarationDetail
	for _, option := range options {
		value := option.ValueID
		if option.BoolValue != nil {
			value = fmt.Sprint(*option.BoolValue)
		}
		details = append(details, detail("acp_options", option.ID+"="+value))
	}
	return details
}
