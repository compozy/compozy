import { type Locale } from "@compozy/i18n";
import * as moves from "@compozy/i18n/messages/agent_moves";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { Pause, Play } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";

import {
  agentAvatarStateLabels,
  Button,
  Eyebrow,
  HoverCardContent,
  Pill,
  cn,
  useRelativeTick,
  type AgentAvatarState,
  type PillTone,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";
import { AgentMark } from "@/systems/agent/components/agent-mark";
import {
  useMarkAgentInstanceSeen,
  agentNextWakeLine,
  agentPauseCopy,
  agentAuthorityCopy,
  agentAvatarAppearance,
  agentInstanceAvatarState,
  agentInstanceCheckInsOptions,
  agentInstanceHeldWithoutMain,
  agentInstanceResumeBlocked,
  agentScopeLabel,
  type AgentInstanceCheckIn,
  type AgentInstancePayload,
} from "@/systems/agent";

import { formatRelativeClock } from "@/systems/agent";

import { heldPhrase } from "../../lib/session-pause";

const STATE_TONE: Partial<Record<AgentAvatarState, PillTone>> = {
  "needs-you": "attn",
  working: "success",
  failed: "destructive",
};

type CheckMark = "quiet" | "reported" | "failed";

const MARK: Record<CheckMark, string> = {
  quiet: "h-1.5 bg-viz-other",
  reported: "h-3 bg-viz-line",
  failed: "h-3 bg-destructive",
};

function checkMark({ result }: AgentInstanceCheckIn): CheckMark {
  if (result === "quiet") return "quiet";
  return result === "failed" ? "failed" : "reported";
}

export function CheckTicks({ checkIns }: { checkIns: readonly AgentInstanceCheckIn[] }) {
  const locale = useLocale();

  const marks = checkIns.map(checkMark);
  const quiet = marks.filter(mark => mark === "quiet").length;
  return (
    <div
      aria-label={m.session_background_span_quiet_with_nothing_to_report(
        {
          span:
            marks.length === 1
              ? m.session_background_last_heartbeat({}, { locale })
              : m.session_background_last_length_heartbeats({ length: marks.length }, { locale }),
          quiet,
        },
        { locale }
      )}
      className="flex h-3 items-center gap-0.5"
      role="img"
    >
      {marks.map((mark, index) => (
        <span
          aria-hidden="true"
          className={cn("min-w-0 flex-1 rounded-xs", MARK[mark])}
          key={index}
        />
      ))}
    </div>
  );
}

/** Reads only when a card opens; an instance with no heartbeats yet shows nothing here. */
function CheckIns({
  instance,
  computerId,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
}) {
  const locale = useLocale();

  const { data } = useQuery(agentInstanceCheckInsOptions(instance, computerId));
  const checkIns = data?.check_ins ?? [];
  const now = useRelativeTick(instance.last_wake_at);
  const last = formatRelativeClock(instance.last_wake_at, now, locale);
  const next =
    instance.state === "paused" ? null : formatRelativeClock(instance.next_wake_at, now, locale);
  const line = [
    last ? m.session_background_last_check_last({ last }, { locale }) : null,
    next ? m.session_background_next_next({ next }, { locale }) : null,
  ]
    .filter(Boolean)
    .join(", ");
  if (checkIns.length === 0 && !line) return null;
  return (
    <div className="flex flex-col gap-1.5">
      {checkIns.length > 0 ? (
        <>
          <Eyebrow className="text-subtle">
            {checkIns.length === 1
              ? m.session_background_last_heartbeat({}, { locale })
              : m.session_background_last_length_heartbeats(
                  { length: checkIns.length },
                  { locale }
                )}
          </Eyebrow>
          <CheckTicks checkIns={checkIns} />
        </>
      ) : null}
      {line ? <span className="text-eyebrow text-subtle">{line}</span> : null}
    </div>
  );
}

/** S7: what wakes it next, so a sleeping agent says what it's waiting for. */
function NextWake({ instance }: { instance: AgentInstancePayload }) {
  const locale = useLocale();
  const now = useRelativeTick(instance.next_wake?.at ?? "");

  // The next heartbeat already reads in the heartbeats line above.
  const line =
    instance.next_wake?.kind === "check" ? null : agentNextWakeLine(instance, now, locale);
  if (!line) return null;
  return (
    <div className="flex flex-col gap-0.5">
      <Eyebrow className="text-subtle">
        {m.session_background_wakes_up_next({}, { locale })}
      </Eyebrow>
      <span className="text-small-body text-fg">{line}</span>
    </div>
  );
}

function doingLine(instance: AgentInstancePayload, locale: Locale) {
  return agentPauseCopy(instance, locale) || instance.now.trim() || null;
}

function AlwaysOnAttention({
  instance,
  computerId,
  canManage,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
  canManage: boolean;
}) {
  const locale = useLocale();

  const markSeen = useMarkAgentInstanceSeen(computerId);
  return (
    <>
      {canManage && instance.attention_dismissible ? (
        <Button
          disabled={markSeen.isPending}
          onClick={() => markSeen.mutate(instance)}
          size="sm"
          type="button"
          variant="quiet"
        >
          {markSeen.isPending
            ? m.session_background_marking_seen({}, { locale })
            : m.session_background_mark_as_seen({}, { locale })}
        </Button>
      ) : null}
      {markSeen.error ? (
        <p role="alert" className="text-small-body text-destructive">
          {markSeen.error.message}
        </p>
      ) : null}
    </>
  );
}

/** What the agent is doing, one pointer away: the card behind every avatar in a row. */
export function AlwaysOnHoverCardContent({
  instance,
  computerId,
  canManage = true,
  canOpen = true,
  onOpen,
  onTogglePause,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
  canManage?: boolean;
  canOpen?: boolean;
  onOpen: () => void;
  onTogglePause: () => void;
}) {
  const locale = useLocale();

  const state = agentInstanceAvatarState(instance);
  const paused = instance.state === "paused";
  const held = agentInstanceHeldWithoutMain(instance);
  const doing = doingLine(instance, locale);
  const waiting = heldPhrase(instance.held_wakes ?? 0, locale);
  return (
    <HoverCardContent align="start" className="flex w-80 flex-col gap-3.5 p-4" sideOffset={8}>
      <div className="flex items-center gap-3">
        <AgentMark
          appearance={agentAvatarAppearance(instance.resolved_appearance, instance.agent_name)}
          label={instance.label}
          provider={instance.provider}
          quietIdle
          size={48}
          state={state}
          surfaceClassName="ring-popover"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="truncate text-heading font-medium text-fg-strong">{instance.label}</span>
          <span className="truncate text-small-body text-muted-foreground">
            {agentScopeLabel(instance.scope, locale)}
          </span>
        </div>
        {state === "unknown" ? null : (
          <Pill size="sm" tone={STATE_TONE[state] ?? "neutral"}>
            {agentAvatarStateLabels(locale)[state]}
          </Pill>
        )}
      </div>
      {doing ? <p className="text-body text-fg">{doing}</p> : null}
      {canManage ? <CheckIns instance={instance} computerId={computerId} /> : null}
      <NextWake instance={instance} />
      {paused && waiting ? (
        <p className="text-small-body text-muted-foreground">
          {waiting} {m.session_background_for_you_to_resume({}, { locale })}
        </p>
      ) : null}
      {agentAuthorityCopy(instance, locale) ? (
        <p className="text-small-body text-warning">{agentAuthorityCopy(instance, locale)}</p>
      ) : null}
      <AlwaysOnAttention instance={instance} computerId={computerId} canManage={canManage} />
      <div className="flex gap-2">
        <Button
          className="flex-1"
          disabled={held ? !canManage : !canOpen}
          onClick={onOpen}
          size="sm"
          type="button"
          variant="secondary"
        >
          {held
            ? moves.agent_moves_show({}, { locale })
            : m.session_background_open_conversation({}, { locale })}
        </Button>
        <Button
          aria-label={
            paused
              ? m.session_background_resume({}, { locale })
              : m.session_background_pause({}, { locale })
          }
          disabled={!canManage || (paused && agentInstanceResumeBlocked(instance))}
          onClick={onTogglePause}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          {paused ? <Play aria-hidden="true" /> : <Pause aria-hidden="true" />}
        </Button>
      </div>
    </HoverCardContent>
  );
}
