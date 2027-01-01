package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/redact"
	shellquote "github.com/kballard/go-shellquote"
)

func detail(field, value string) ProjectDeclarationDetail {
	return ProjectDeclarationDetail{Field: field, Value: redact.String(value)}
}

// A command argument can contain several shell words, including quoted assignments.
var commandAssignment = regexp.MustCompile(
	`(?:^|[[:space:];&|()])[A-Za-z_][A-Za-z0-9_]*=(?:'[^']*'|"(?:[^"\\]|\\.)*"|\\.|\$\(|[^[:space:];&|()'"\\])+`,
)

// An argv element cannot contain NUL. Shield only the assignment separator so
// the redactor can still inspect credentials inside the command substitution.
const substitutionSeparator = "\x00"

func maskAssignment(match string) string {
	name, value, _ := strings.Cut(match, "=")
	// Escaped and single-quoted substitutions are literal values. Mask only the text before the first
	// active substitution. The text after it can contain code that runs.
	doubleQuoted := false
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
		case '"':
			doubleQuoted = !doubleQuoted
		case '\'':
			if !doubleQuoted {
				if end := strings.IndexByte(value[i+1:], '\''); end >= 0 {
					i += end + 1
				}
			}
		case '`', '$':
			if value[i] == '`' || strings.HasPrefix(value[i:], "$(") {
				prefix := value[:i]
				if strings.Trim(prefix, `"'`) != "" {
					prefix = redact.Marker
					if doubleQuoted {
						prefix += `"`
					}
				}
				return name + substitutionSeparator + prefix + value[i:]
			}
		}
	}
	return name + "=" + redact.Marker
}

// A shell can combine its script flag with other flags, such as -ec, and accepts flags before the script.
var shellScriptFlag = regexp.MustCompile(`^-[abefhiklmnprstuvx]*c[abefhiklmnprstuvx]*$`)

// Redact each argument before quoting. Quoting first can hide a sensitive flag from the redactor.
func reviewCommandLine(argv []string) string {
	parts := slices.Clone(argv)
	script := false
	for i, part := range argv {
		if strings.Contains(part, substitutionSeparator) {
			return redact.Marker
		}
		if !script && isEnvironmentAssignment(part) {
			name, _, _ := strings.Cut(part, "=")
			parts[i] = name + "=" + redact.Marker
			continue
		}
		script = shellScriptFlag.MatchString(part) || script && strings.HasPrefix(part, "-")
		parts[i] = commandAssignment.ReplaceAllStringFunc(part, maskAssignment)
	}
	// Keep the separator shielded through the final pass over the quoted line.
	line := redact.String(shellquote.Join(diagnostics.RedactArgs(parts)...))
	return strings.ReplaceAll(line, substitutionSeparator, "=")
}

func reviewLaunchCommand(field, command string) ProjectDeclarationDetail {
	argv, err := SplitCommand(command)
	if err != nil {
		return ProjectDeclarationDetail{Field: field, Value: redact.Marker}
	}
	return ProjectDeclarationDetail{Field: field, Value: reviewCommandLine(argv)}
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
		details = append(details, reviewLaunchCommand("command", *p.Command))
	}
	if p.BaseURL != nil {
		details = append(details, detail("base_url", reviewBaseURL(*p.BaseURL)))
	}
	if p.AuthStatusCmd != nil {
		details = append(details, reviewLaunchCommand("auth_status_command", *p.AuthStatusCmd))
	}
	if p.AuthLoginCmd != nil {
		details = append(details, reviewLaunchCommand("auth_login_command", *p.AuthLoginCmd))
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
		{Field: "command", Value: reviewCommandLine(append([]string{h.Command}, h.Args...))},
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
