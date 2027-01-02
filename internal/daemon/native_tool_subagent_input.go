package daemon

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
)

type nativeSubagentIDInput struct {
	SubagentID string `json:"subagent_id"`
}

const (
	subagentInvalidRequestCode = "invalid_request"
	subagentIDPayloadKey       = "subagent_id"
	parentSessionIDPayloadKey  = "parent_session_id"
	subagentStatusPayloadKey   = "status"
)

type nativeSubagentCancelInput struct {
	SubagentID string `json:"subagent_id"`
	Reason     string `json:"reason"`
}

type nativeSubagentTargetInput struct {
	Agent           string                             `json:"agent"`
	Provider        string                             `json:"provider"`
	Model           string                             `json:"model"`
	ReasoningEffort string                             `json:"reasoning_effort"`
	Speed           string                             `json:"speed"`
	ACPOptions      []contract.AgentACPOptionSelection `json:"acp_options"`
	RuntimePolicy   string                             `json:"runtime_policy"`
}

type nativeSubagentHandoffInput struct {
	Objections string   `json:"objections"`
	Findings   string   `json:"findings"`
	Files      []string `json:"files"`
}

type nativeSubagentDelegateInput struct {
	Computer        string                      `json:"computer,omitempty"`
	Files           []string                    `json:"files"`
	ReturnFiles     []string                    `json:"return_files"`
	PriorSubagentID string                      `json:"prior_subagent_id"`
	SignalKeys      []string                    `json:"signal_keys"`
	Handoff         *nativeSubagentHandoffInput `json:"handoff"`
	Isolation       string                      `json:"isolation"`
	BaseRef         string                      `json:"base_ref"`
	Task            string                      `json:"task"`
	Title           string                      `json:"title"`
	Role            string                      `json:"role"`
	Target          nativeSubagentTargetInput   `json:"target"`
	Mode            string                      `json:"mode"`
	TimeoutMS       *int64                      `json:"timeout_ms"`
	IdempotencyKey  string                      `json:"idempotency_key"`
	PermissionMode  string                      `json:"permission_mode"`
	Tools           []string                    `json:"tools"`
	Skills          []string                    `json:"skills"`
	MCPServers      []string                    `json:"mcp_servers"`
	WorkspacePaths  []string                    `json:"workspace_paths"`
	Labels          map[string]*string          `json:"labels"`
}

func (in nativeSubagentDelegateInput) request(caller session.SubagentCaller) (session.SubagentRequest, error) {
	if err := in.validate(); err != nil {
		return session.SubagentRequest{}, err
	}
	labels := make(map[string]string, len(in.Labels))
	for key, value := range in.Labels {
		labels[strings.TrimSpace(key)] = strings.TrimSpace(*value)
	}
	title := in.Title
	if title == "" {
		title, _, _ = strings.Cut(in.Task, "\n")
		title = string([]rune(title)[:min(512, utf8.RuneCountInString(title))])
	}
	timeout := int64(600000)
	if in.TimeoutMS != nil {
		timeout = max(1000, min(3600000, *in.TimeoutMS))
	}
	mode := config.PermissionMode(in.PermissionMode)
	if mode == "inherit" {
		mode = ""
	}
	var narrowing *session.SubagentPermissionNarrowing
	if in.Tools != nil || in.Skills != nil || in.MCPServers != nil || in.WorkspacePaths != nil {
		narrowing = &session.SubagentPermissionNarrowing{
			Tools:          in.Tools,
			Skills:         in.Skills,
			MCPServers:     in.MCPServers,
			WorkspacePaths: in.WorkspacePaths,
		}
	}
	var handoff *session.SubagentHandoff
	if in.Handoff != nil {
		handoff = &session.SubagentHandoff{
			Objections: in.Handoff.Objections,
			Findings:   in.Handoff.Findings,
			Files:      in.Handoff.Files,
		}
	}
	return session.SubagentRequest{
		Computer: strings.TrimSpace(in.Computer), Files: in.Files, ReturnFiles: in.ReturnFiles,
		SignalKeys:      in.SignalKeys,
		PriorSubagentID: strings.TrimSpace(in.PriorSubagentID),
		Handoff:         handoff,
		Isolation:       in.Isolation,
		BaseRef:         in.BaseRef,
		Caller:          caller,
		Task:            in.Task,
		Labels:          labels,
		Title:           title,
		Role:            cmp.Or(in.Role, "general"),
		Mode:            cmp.Or(in.Mode, session.SubagentModeAsync),
		Timeout:         time.Duration(timeout) * time.Millisecond,
		IdempotencyKey:  cmp.Or(in.IdempotencyKey, caller.ToolCallID),
		PermissionMode:  mode,
		Narrowing:       narrowing,
		Target: session.SubagentTarget{
			Agent:           in.Target.Agent,
			Provider:        in.Target.Provider,
			Model:           in.Target.Model,
			ReasoningEffort: in.Target.ReasoningEffort,
			Speed:           in.Target.Speed,
			ACPOptions:      contract.ACPOptionSelectionsFromPayload(in.Target.ACPOptions),
			RuntimePolicy:   in.Target.RuntimePolicy,
		},
	}, nil
}

func (in nativeSubagentDelegateInput) validate() error {
	invalid := func(message string) error {
		return &session.SubagentError{
			Code:    subagentInvalidRequestCode,
			Message: message,
			Err:     session.ErrSubagentInvalidRequest,
		}
	}
	if err := validateSubagentLabels(in.Labels); err != nil {
		return err
	}
	if strings.TrimSpace(in.Task) == "" {
		return invalid("task is required.")
	}
	if utf8.RuneCountInString(in.Task) > 120000 {
		return invalid("task exceeds 120000 characters.")
	}
	if utf8.RuneCountInString(in.Title) > 512 {
		return invalid("title exceeds 512 characters.")
	}
	if utf8.RuneCountInString(in.IdempotencyKey) > 256 {
		return invalid("idempotency_key exceeds 256 characters.")
	}
	if utf8.RuneCountInString(in.PriorSubagentID) > 64 {
		return invalid("prior_subagent_id exceeds 64 characters.")
	}
	if len(in.SignalKeys) > 100 {
		return invalid("signal_keys exceeds 100 entries.")
	}
	if slices.ContainsFunc(in.SignalKeys, func(key string) bool { return utf8.RuneCountInString(key) > 200 }) {
		return invalid("signal_keys entry exceeds 200 characters.")
	}
	if in.Handoff != nil {
		if utf8.RuneCountInString(in.Handoff.Objections) > 40000 {
			return invalid("handoff.objections exceeds 40000 characters.")
		}
		if utf8.RuneCountInString(in.Handoff.Findings) > 40000 {
			return invalid("handoff.findings exceeds 40000 characters.")
		}
	}
	if !slices.Contains([]string{"", "general", "implementation", "research", "review", "design", "test"}, in.Role) {
		return invalid("role must be general, implementation, research, review, design, or test.")
	}
	if !slices.Contains([]string{"", "async", "wait"}, in.Mode) {
		return invalid("mode must be async or wait.")
	}
	if !slices.Contains(
		[]string{"", "inherit", "deny-all", "approve-reads", "approve-edits", "auto", "approve-all"},
		in.PermissionMode,
	) {
		return invalid("permission_mode must be inherit, deny-all, approve-reads, approve-edits, auto, or approve-all.")
	}
	if !slices.Contains([]string{"", "normal", "fast"}, in.Target.Speed) {
		return invalid("target.speed must be normal or fast.")
	}
	if !slices.Contains(
		[]string{"", session.RuntimePolicyInherit, session.RuntimePolicyPinned},
		in.Target.RuntimePolicy,
	) {
		return invalid("target.runtime_policy must be inherit or pinned.")
	}
	return in.validatePinnedRuntimePolicy(invalid)
}

// validatePinnedRuntimePolicy checks the target fields that a pinned runtime
// policy forbids. A pinned policy resolves the runtime from the agent catalog,
// so an explicit provider, model, reasoning effort or speed would contradict it.
func (in nativeSubagentDelegateInput) validatePinnedRuntimePolicy(
	invalid func(message string) error,
) error {
	if in.Target.RuntimePolicy != session.RuntimePolicyPinned {
		return nil
	}
	if strings.TrimSpace(in.Target.Agent) == "" {
		return invalid("target.agent is required when target.runtime_policy is pinned.")
	}
	if strings.TrimSpace(in.Target.Provider) != "" ||
		strings.TrimSpace(in.Target.Model) != "" ||
		strings.TrimSpace(in.Target.ReasoningEffort) != "" ||
		strings.TrimSpace(in.Target.Speed) != "" {
		return invalid(
			"target.runtime_policy pinned cannot be combined with explicit provider, model, reasoning_effort, or speed.",
		)
	}
	return nil
}

func validateSubagentLabels(labels map[string]*string) error {
	invalid := func(message string) error {
		return &session.SubagentError{
			Code:    subagentInvalidRequestCode,
			Message: message,
			Err:     session.ErrSubagentInvalidRequest,
		}
	}
	if len(labels) > 16 {
		return invalid("labels exceeds 16 keys.")
	}
	total := 0
	seen := make(map[string]bool, len(labels))
	for key, value := range labels {
		if value == nil {
			return invalid("labels contains an invalid key or value.")
		}
		key = strings.TrimSpace(key)
		*value = strings.TrimSpace(*value)
		if key == "" || len(key) > 32 || len(*value) > 256 || seen[key] ||
			slices.Contains(
				[]string{
					subagentIDPayloadKey,
					parentSessionIDPayloadKey,
					"workspace_id",
					"event",
					"timestamp",
					subagentStatusPayloadKey,
				},
				key,
			) {
			return invalid("labels contains an invalid key or value.")
		}
		seen[key] = true
		total += len(key) + len(*value)
	}
	if total > 2048 {
		return invalid("labels exceeds 2048 bytes.")
	}
	return nil
}
