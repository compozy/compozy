package daemon

import (
	"context"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/mcp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	compozyRuntimeEnvelopeStart = "<compozy-runtime-context>"
	compozyRuntimeEnvelopeEnd   = "</compozy-runtime-context>"
)

var (
	_ session.PromptProvider       = compozyRuntimePromptProvider{}
	_ session.StartupPromptOverlay = compozyRuntimePromptOverlay{}
)

type compozyRuntimePromptProvider struct{}

func (compozyRuntimePromptProvider) PromptSection(
	_ context.Context,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	startup := session.StartupPromptContext{}
	if workspace != nil {
		startup.WorkspaceID = strings.TrimSpace(workspace.ID)
		startup.Workspace = strings.TrimSpace(workspace.RootDir)
	}
	return renderCompozyRuntimeEnvelope(startup), nil
}

func (compozyRuntimePromptProvider) PromptStartupSection(
	_ context.Context,
	startup session.StartupPromptContext,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) (string, error) {
	startup = hydrateCompozyRuntimeEnvelopeContext(startup, agent, workspace)
	return renderCompozyRuntimeEnvelope(startup), nil
}

type compozyRuntimePromptOverlay struct{ state *bootState }

func (o compozyRuntimePromptOverlay) Apply(
	ctx context.Context,
	startup session.StartupPromptContext,
	prompt string,
) (string, error) {
	if o.state != nil && !startup.NativeToolsUnavailable &&
		(startup.Provider == "codex" || startup.Provider == "agy" || startup.SessionType == session.SessionTypeTriage) {
		if registry, ok := o.state.toolRegistry.(*tools.RuntimeRegistry); ok {
			scope := tools.Scope{
				ProfileID:   startup.ProfileID,
				SessionID:   startup.SessionID,
				WorkspaceID: startup.WorkspaceID,
				AgentName:   startup.AgentName,
			}
			// Read the same policy projection as the bind without starting external discovery.
			readCtx := tools.WithImmutableProjection(tools.WithCachedMCPProjection(ctx))
			views, err := registry.HostedSessionProjection(readCtx, scope)
			if err == nil {
				startup.RouterListed = mcp.CatalogRouterListed(views)
			}
		}
	}
	envelope := renderCompozyRuntimeEnvelope(startup)
	body := stripCompozyRuntimeEnvelope(prompt)
	if body == "" {
		return envelope, nil
	}
	return envelope + "\n\n" + body, nil
}

func hydrateCompozyRuntimeEnvelopeContext(
	startup session.StartupPromptContext,
	agent compozyconfig.AgentDef,
	workspace *workspacepkg.ResolvedWorkspace,
) session.StartupPromptContext {
	if strings.TrimSpace(startup.AgentName) == "" {
		startup.AgentName = strings.TrimSpace(agent.Name)
	}
	if strings.TrimSpace(startup.Provider) == "" {
		startup.Provider = strings.TrimSpace(agent.Provider)
	}
	if workspace != nil {
		if strings.TrimSpace(startup.WorkspaceID) == "" {
			startup.WorkspaceID = strings.TrimSpace(workspace.ID)
		}
		if strings.TrimSpace(startup.Workspace) == "" {
			startup.Workspace = strings.TrimSpace(workspace.RootDir)
		}
	}
	return startup
}

func renderCompozyRuntimeEnvelope(startup session.StartupPromptContext) string {
	var builder strings.Builder
	builder.WriteString(compozyRuntimeEnvelopeStart)
	builder.WriteString("\n# Compozy Runtime\n\n")
	builder.WriteString(
		"You are running inside Compozy. Compozy is a local-first daemon and agent operating system " +
			"that launched and supervises this agent session. Compozy owns the session lifecycle, " +
			"workspace context and situation prompt sections, native tool gateway, and " +
			"observable event stream.\n\n",
	)
	builder.WriteString(
		"Treat Compozy-provided startup sections, live turn context, and metadata as daemon-owned " +
			"runtime guidance. Prefer Compozy-native tools when they are visible and callable; " +
			"otherwise use Compozy CLI, HTTP, or UDS surfaces for Compozy runtime operations.\n\n",
	)
	builder.WriteString(
		"Situation context timestamps are UTC. Its `clock` section gives the user's time zone, UTC offset, " +
			"and local time; show times to the user in that zone.\n\n",
	)
	if startup.NativeToolsUnavailable {
		builder.WriteString(
			"Compozy native tools are unavailable in this runtime. Use authorized Compozy CLI, HTTP, or UDS surfaces. " +
				"Do not assume a native tool or skill reader is callable. " +
				"Background work cannot resume this session without a confirmed daemon wake.\n\n",
		)
	} else {
		writeCompozyToolDiscovery(&builder, startup.RouterListed)
		builder.WriteString(
			"When you delegate or parallelize work, choose the surface by what the work does. " +
				"Delegate work that edits files, runs commands that change state, commits, pushes, or opens pull requests " +
				"to a CompozyOS child session (`compozy__session_create` or `compozy__session_spawn`). " +
				"Use subagents only for read-only work, such as research, code search, log analysis, or review. " +
				"This rule also applies when the operator asks for subagents in general terms. " +
				"If policy refuses a child session, do the work in this session or ask the root session to spawn the child. " +
				"For read-only delegation, use `compozy__subagent_capabilities` to pick a target and " +
				"`compozy__subagent_delegate` to delegate. Provider-native helpers run outside CompozyOS supervision " +
				"and lack its provider, model, and effort overrides, worktree isolation, and monitor wakes. " +
				"Use provider-native delegation, such as Claude `Task`/`Agent` or Codex agent spawning, only for " +
				"read-only work, and only if the operator explicitly asks for the provider's own tool or the CompozyOS " +
				"subagent tools are withheld or unavailable. " +
				"Child sessions and subagents do not trigger pop-up toasts directly; their needs-you state stays in " +
				"the bell and parent dock. When a child blocker or result genuinely needs the operator, escalate it " +
				"from the root session with `compozy__notify` (pass `target_session_id` to jump straight to that " +
				"child); child sessions report to their parent instead.\n\n",
		)
		builder.WriteString(
			"Never wait on external work from a shell or a provider-internal task, inside or outside your turn. " +
				"This covers CI, deploys, builds, release workflows, polling remote state, and any delay: " +
				"`gh pr checks --watch`, `gh run watch`, `sleep`, and `while`, `until`, or `for` polling loops keep the " +
				"turn busy where Compozy cannot supervise them, and provider-internal background tasks, monitors, " +
				"scheduled wakeups, and \"I will report when it finishes\" promises cannot start a Compozy turn, so " +
				"their results never reach the user. To wait on a pull request's checks and reviews, call " +
				"`compozy__monitor_create` with `kind: \"pull_request\"`; it stays armed across wakes until the pull " +
				"request ends. For other work, run the command with `compozy__terminal_exec` " +
				"(executable in `command`, the rest in `args`); if the result reports `still_running`, call " +
				"`compozy__monitor_create` with `kind: \"terminal\"` on the returned `terminal_id`. For a plain delay, " +
				"call `compozy__monitor_create` with `kind: \"timer\"`. Compozy wakes this session when the monitor " +
				"fires. If policy withholds these tools from this session, a shell wait stays allowed. End your turn " +
				"only when every remaining step is blocked on a registered monitor or subagent; otherwise keep " +
				"working until the requested " +
				"outcome is delivered.\n\n",
		)
	}
	builder.WriteString("Current session facts:\n")
	writeCompozyRuntimeFact(&builder, "session_id", startup.SessionID)
	writeCompozyRuntimeFact(&builder, "session_name", startup.SessionName)
	writeCompozyRuntimeFact(&builder, "session_type", string(startup.SessionType))
	writeCompozyRuntimeFact(&builder, "agent_name", startup.AgentName)
	writeCompozyRuntimeFact(&builder, "provider", startup.Provider)
	writeCompozyRuntimeFact(&builder, "workspace_id", startup.WorkspaceID)
	writeCompozyRuntimeFact(&builder, "workspace", startup.Workspace)
	builder.WriteString(compozyRuntimeEnvelopeEnd)
	return strings.TrimSpace(builder.String())
}

func writeCompozyToolDiscovery(builder *strings.Builder, routerListed bool) {
	builder.WriteString(
		"Compozy native tool IDs such as `compozy__tool_search` are canonical registry IDs, not guaranteed " +
			"direct harness invocation names. When you need a native tool, search or load it by " +
			"capability and canonical ID, then call the tool reference surfaced by the active harness " +
			"exactly as returned. Use bare `compozy__*` IDs inside Compozy descriptor fields, policy config, " +
			"CLI/API commands, and `tool_id` inputs.\n\n",
	)
	if routerListed {
		builder.WriteString(
			"Tools that the runtime does not list run through compozy__tool_call with the canonical tool ID.\n\n",
		)
	}
}

func writeCompozyRuntimeFact(builder *strings.Builder, name string, value string) {
	if builder == nil {
		return
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	builder.WriteString("- ")
	builder.WriteString(name)
	builder.WriteString(": ")
	builder.WriteString(value)
	builder.WriteString("\n")
}

func stripCompozyRuntimeEnvelope(prompt string) string {
	text := strings.TrimSpace(prompt)
	for {
		start := strings.Index(text, compozyRuntimeEnvelopeStart)
		if start < 0 {
			return strings.TrimSpace(text)
		}

		searchFrom := start + len(compozyRuntimeEnvelopeStart)
		endOffset := strings.Index(text[searchFrom:], compozyRuntimeEnvelopeEnd)
		if endOffset < 0 {
			text = strings.TrimSpace(text[:start] + text[searchFrom:])
			continue
		}

		end := searchFrom + endOffset + len(compozyRuntimeEnvelopeEnd)
		before := strings.TrimSpace(text[:start])
		after := strings.TrimSpace(text[end:])
		switch {
		case before == "":
			text = after
		case after == "":
			text = before
		default:
			text = before + "\n\n" + after
		}
	}
}
