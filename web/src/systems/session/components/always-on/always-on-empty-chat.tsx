import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * S7 Always-on Empty-Chat Kickoff inside an always-on main session with zero messages:
 * 1. AgentMark avatar, display name, scope pill, and 1-sentence purpose
 * 2. Connected tools readiness chips (or `Connect an app` contextual link)
 * 3. 3 clickable starter cards guiding into a read-only preview check before scheduling
 */
import { ArrowRight, CheckCircle2, Clock3, Eye, Plug, Plus } from "@compozy/ui/icons";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  Button,
  Pill,
  cn,
  type AgentAvatarAppearance,
} from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  AgentMark,
  agentScopeLabel,
  useAgentIdentityView,
  useAgents,
  type AgentInstancePayload,
} from "@/systems/agent";

import { useSessionMCP } from "../../hooks/use-session-mcp";
import { sessionMCPSummary } from "../../lib/session-mcp-view";
import type { SessionPayload } from "../../types";

export interface AlwaysOnEmptyChatTool {
  id: string;
  name: string;
}

export interface AlwaysOnEmptyChatStarter {
  id: string;
  title: string;
  subtitle: string;
  requiresApp?: boolean;
  prompt: string;
}

const READ_PREVIEW_PROMPT =
  "Run a read-only preview of my connected tools and show what you find before scheduling anything.";

const CONNECTED_STARTERS = (locale: Locale): readonly AlwaysOnEmptyChatStarter[] => [
  {
    id: "read-preview",
    get title() {
      return m.session_background_run_a_read_preview({}, { locale });
    },
    get subtitle() {
      return m.session_background_verify_what_this_agent_reads_before_scheduling_a({}, { locale });
    },
    prompt: READ_PREVIEW_PROMPT,
  },
  {
    id: "watch-reply",
    get title() {
      return m.session_background_watch_for_a_reply({}, { locale });
    },
    get subtitle() {
      return m.session_background_preview_a_thread_first_then_alert_if_unanswered({}, { locale });
    },
    prompt:
      "Preview reading my latest open thread first, then watch for a reply and propose a follow-up if it goes quiet.",
  },
  {
    id: "recurring-brief",
    get title() {
      return m.session_background_schedule_a_recurring_brief({}, { locale });
    },
    get subtitle() {
      return m.session_background_preview_your_morning_summary_before_turning_on_daily(
        {},
        { locale }
      );
    },
    prompt: "Preview today's schedule first, then set up a weekday morning briefing at 08:00.",
  },
];

const NO_TOOLS_STARTERS = (locale: Locale): readonly AlwaysOnEmptyChatStarter[] => [
  {
    id: "personal-reminder",
    get title() {
      return m.session_background_set_a_personal_reminder({}, { locale });
    },
    get subtitle() {
      return m.session_background_runs_on_your_schedule_with_no_apps_needed({}, { locale });
    },
    prompt: "Remind me Friday at 10:00 to review my open follow-ups.",
  },
  {
    id: "weekly-wrapup",
    get title() {
      return m.session_background_weekly_friday_wrap_up({}, { locale });
    },
    get subtitle() {
      return m.session_background_collect_open_loose_ends_every_friday_at_16({}, { locale });
    },
    prompt: "Every Friday at 16:30, send me a short wrap-up of unresolved items we discussed.",
  },
  {
    id: "connect-app-watch",
    get title() {
      return m.session_background_watch_a_connected_app({}, { locale });
    },
    get subtitle() {
      return m.session_background_connect_an_app_to_verify_updates_read_only({}, { locale });
    },
    requiresApp: true,
    prompt: "Preview reading my connected app before turning on a watch.",
  },
];

export interface AlwaysOnEmptyChatProps {
  agentLabel: string;
  appearance: AgentAvatarAppearance;
  provider?: string | null;
  scopeLabel: string;
  description?: string | null;
  connectedTools: readonly AlwaysOnEmptyChatTool[];
  readOnly?: boolean;
  onSelectPrompt: (prompt: string) => void;
  onRunReadPreview?: () => void;
  onConnectApp?: () => void;
}

function starterIcon(card: AlwaysOnEmptyChatStarter) {
  if (card.requiresApp) return Plug;
  if (card.id === "read-preview") return Eye;
  return Clock3;
}

/** Pure kickoff surface for an empty always-on main session. */
export function AlwaysOnEmptyChat({
  agentLabel,
  appearance,
  provider = null,
  scopeLabel,
  description,
  connectedTools,
  readOnly = false,
  onSelectPrompt,
  onRunReadPreview,
  onConnectApp,
}: AlwaysOnEmptyChatProps) {
  const locale = useLocale();

  const hasConnectedTools = connectedTools.length > 0;
  const starters = hasConnectedTools ? CONNECTED_STARTERS(locale) : NO_TOOLS_STARTERS(locale);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [showConnectPrompt, setShowConnectPrompt] = useState(false);

  const purpose =
    description?.trim() ||
    m.session_background_watches_your_work_quietly_and_speaks_up_when({}, { locale });

  const handleStarterClick = (card: AlwaysOnEmptyChatStarter) => {
    if (!hasConnectedTools && card.requiresApp) {
      setShowConnectPrompt(true);
      setSelectedId(card.id);
      return;
    }
    setShowConnectPrompt(false);
    setSelectedId(card.id);
    onSelectPrompt(card.prompt);
  };

  const handlePreviewClick = () => {
    if (onRunReadPreview) {
      onRunReadPreview();
      return;
    }
    setShowConnectPrompt(false);
    setSelectedId("read-preview");
    onSelectPrompt(READ_PREVIEW_PROMPT);
  };

  return (
    <div
      className="flex min-h-full w-full min-w-0 flex-1 flex-col items-center justify-center px-6 py-10"
      data-testid="always-on-empty-chat"
    >
      <div className="flex w-full max-w-2xl flex-col items-center gap-6 text-center">
        <div className="flex flex-col items-center gap-3">
          <AgentMark
            appearance={appearance}
            label={agentLabel}
            provider={provider}
            quietIdle
            size={64}
            state="idle"
          />
          <div className="flex flex-col items-center gap-1">
            <div className="flex flex-wrap items-center justify-center gap-2">
              <h2 className="text-ui-title-lg font-medium text-fg-strong">{agentLabel}</h2>
              <Pill size="xs" tone="neutral">
                {scopeLabel}
              </Pill>
            </div>
            <p className="max-w-md text-body text-muted-foreground">{purpose}</p>
          </div>
        </div>

        <div
          className="flex flex-wrap items-center justify-center gap-2"
          data-testid="always-on-empty-chat-tools"
        >
          {hasConnectedTools ? (
            <>
              {connectedTools.map(tool => (
                <Pill className="gap-1.5" key={tool.id} size="sm" tone="neutral">
                  <Plug aria-hidden="true" className="size-3 text-muted-foreground" />
                  <span>
                    {tool.name} {m.session_background_ready({}, { locale })}
                  </span>
                  <CheckCircle2 aria-hidden="true" className="size-3 text-success" />
                </Pill>
              ))}
              {!readOnly ? (
                <Button onClick={handlePreviewClick} size="xs" type="button" variant="secondary">
                  <Eye aria-hidden="true" className="size-3" />
                  {m.session_background_preview_read({}, { locale })}
                </Button>
              ) : null}
            </>
          ) : (
            <div className="flex flex-wrap items-center justify-center gap-2 rounded-lg bg-sunken px-4 py-2.5">
              <Plug aria-hidden="true" className="size-3.5 text-subtle" />
              <span className="text-small-body text-muted-foreground">
                {m.session_background_no_external_apps_connected_yet({}, { locale })}
              </span>
              {!readOnly && onConnectApp ? (
                <Button onClick={onConnectApp} size="xs" type="button" variant="secondary">
                  <Plus aria-hidden="true" className="size-3" />
                  {m.session_background_connect_an_app({}, { locale })}
                </Button>
              ) : null}
            </div>
          )}
        </div>

        {showConnectPrompt && !hasConnectedTools ? (
          <Alert
            className="w-full text-left"
            data-testid="always-on-empty-chat-connect"
            variant="neutral"
          >
            <Plug aria-hidden="true" className="size-4" />
            <AlertDescription>
              {m.session_background_connect_an_app_to_run_verified_read_only({}, { locale })}
            </AlertDescription>
            {!readOnly && onConnectApp ? (
              <AlertActions>
                <Button onClick={onConnectApp} size="xs" type="button">
                  <Plus aria-hidden="true" className="size-3" />
                  {m.session_background_connect_an_app({}, { locale })}
                </Button>
              </AlertActions>
            ) : null}
          </Alert>
        ) : null}

        <div
          className="grid w-full grid-cols-1 gap-3 text-left sm:grid-cols-3"
          data-testid="always-on-empty-chat-starters"
        >
          {starters.map(card => {
            const StarterIcon = starterIcon(card);
            const selected = selectedId === card.id;
            return (
              <button
                className={cn(
                  "group flex cursor-pointer flex-col gap-2 rounded-lg bg-card p-4 text-left shadow-card transition-colors hover:bg-surface-2 focus-visible:shadow-focus-ring focus-visible:outline-none disabled:cursor-default disabled:opacity-60",
                  selected && "bg-selected shadow-inset-strong"
                )}
                disabled={readOnly}
                key={card.id}
                onClick={() => handleStarterClick(card)}
                type="button"
              >
                <div className="flex items-center justify-between gap-2">
                  <StarterIcon aria-hidden="true" className="size-4 text-muted-foreground" />
                  <ArrowRight
                    aria-hidden="true"
                    className="size-3.5 text-subtle transition-transform group-hover:translate-x-0.5"
                  />
                </div>
                <span className="text-small-body font-medium text-fg-strong">{card.title}</span>
                <span className="text-eyebrow text-muted-foreground">{card.subtitle}</span>
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

export interface AlwaysOnEmptyChatContainerProps {
  agentName: string;
  session: SessionPayload;
  instance?: AgentInstancePayload | null;
  workspaceId: string;
  readOnly?: boolean;
  onSelectPrompt: (prompt: string) => void;
}

function resolveScopeLabel(
  session: SessionPayload,
  instance: AgentInstancePayload | null | undefined,
  workspaceId: string,
  locale: Locale = getLocale()
): string {
  if (instance?.scope) return agentScopeLabel(instance.scope);
  if (session.scope === "global" || !workspaceId) return m.session_background_user({}, { locale });
  const folder = session.workspace_path?.split("/").filter(Boolean).pop();
  return folder || workspaceId;
}

function collectReadyEmptyChatTools(
  mcpData: ReturnType<typeof useSessionMCP>["data"],
  summary: ReturnType<typeof sessionMCPSummary>
): AlwaysOnEmptyChatTool[] {
  if (mcpData) {
    const tools: AlwaysOnEmptyChatTool[] = [];
    for (const row of mcpData.compozy_servers) {
      if (row.state === "ready") {
        tools.push({ id: `compozy:${row.owner}:${row.name}`, name: row.name });
      }
    }
    for (const row of mcpData.runtime_servers.servers) {
      if (row.state === "loaded_by_runtime") {
        tools.push({ id: `runtime:${row.name}`, name: row.name });
      }
    }
    return tools;
  }
  if (summary && summary.usable > 0) {
    return [
      {
        id: "summary-ready",
        name: `${summary.usable} ${summary.usable === 1 ? "app" : "apps"}`,
      },
    ];
  }
  return [];
}

/** Connected kickoff wrapper that reads live identity and MCP server readiness for the session. */
export function AlwaysOnEmptyChatContainer({
  agentName,
  session,
  instance = null,
  workspaceId,
  readOnly = false,
  onSelectPrompt,
}: AlwaysOnEmptyChatContainerProps) {
  const locale = useLocale();

  const navigate = useNavigate();
  const computerId = useCurrentComputerId(session.computerId);
  const remote = isRemoteComputerId(computerId);
  const identity = useAgentIdentityView(agentName);
  const agentsQuery = useAgents(workspaceId || null, {
    enabled: !remote,
    profile: session.profile_name,
  });
  const definition = agentsQuery.data?.find(agent => agent.name === agentName);
  const summary = sessionMCPSummary(session);
  const mcpModel = useSessionMCP(workspaceId, session.id, session.profile_name, {
    open: summary !== null && !readOnly,
    pendingReload: summary?.pending_reload === true,
  });
  const readyTools = collectReadyEmptyChatTools(mcpModel.data, summary);

  return (
    <AlwaysOnEmptyChat
      agentLabel={instance?.label || identity.label}
      appearance={identity.appearance}
      connectedTools={readyTools}
      description={definition?.description}
      onConnectApp={remote ? undefined : () => void navigate({ to: "/settings/mcp" })}
      onSelectPrompt={onSelectPrompt}
      provider={definition?.provider ?? session.runtime.effective?.provider ?? null}
      readOnly={readOnly}
      scopeLabel={resolveScopeLabel(session, instance, workspaceId, locale)}
    />
  );
}
