import type {
  AlwaysOnLineTone,
  SessionInstanceSummaryPayload,
} from "@compozy/client-core/always-on";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import {
  Button,
  HoverCardContent,
  KindIcon,
  Pill,
  Time,
  cn,
  providerKindIconRegistry,
  useRelativeTick,
} from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import type { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { formatRelativeClock } from "@/systems/agent/lib/agent-time";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";
import type { ProfileOwner } from "@/systems/profiles/lib/profile-scope";

import {
  type AlwaysOnRowSummaryView,
  formatNextCheckLabel,
} from "../../lib/always-on-session-view";
import type { SessionRowComputerInfo } from "../../lib/session-list-computer";
import type { SessionRowLocation } from "../../lib/session-row-location";
import type { SessionPayload, SessionRuntimeLabel } from "../../types";
import { SESSION_ROW_END_SLOT_FRAME, SESSION_ROW_TRAILING_FRAME } from "./session-list-row-frame";
import { SessionRowLocationLine } from "./session-list-row-location";

const LINE2_TONE: Record<AlwaysOnLineTone, string> = {
  accent: "text-brand-strong",
  warning: "text-warning",
  danger: "text-destructive",
  subtle: "text-subtle",
};

function formatHoverCheckLine(
  summary: SessionInstanceSummaryPayload,
  now: number,
  locale: Locale
): string {
  const lastCheck = formatRelativeClock(summary.last_check_at, now, locale);
  const nextCheck =
    summary.state === "paused"
      ? null
      : formatNextCheckLabel(summary.next_wake_at, new Date(now), locale);
  return [
    lastCheck ? m.session_sidebar_last_check_last({ last: lastCheck }, { locale }) : null,
    nextCheck,
  ]
    .filter(Boolean)
    .join(" · ");
}

function AlwaysOnHoverScheduleMeta({ summary }: { summary: SessionInstanceSummaryPayload }) {
  const locale = useLocale();

  const now = useRelativeTick(summary.last_check_at ?? "");
  const checkLine = formatHoverCheckLine(summary, now, locale);
  const watches = summary.active_schedules_count;
  if (!checkLine && watches <= 0) return null;
  return (
    <div className="flex flex-col gap-1 border-t border-line-soft pt-2.5 text-eyebrow text-subtle">
      {checkLine ? <span>{checkLine}</span> : null}
      {watches > 0 ? (
        <span>
          {watches}{" "}
          {watches === 1
            ? m.session_sidebar_active_watch({}, { locale })
            : m.session_sidebar_active_watches({}, { locale })}
        </span>
      ) : null}
    </div>
  );
}

export function AlwaysOnRowHoverDetails({
  session,
  summary,
  title,
  agent,
  runtime,
  location,
  avatarState,
}: {
  session: SessionPayload;
  summary: SessionInstanceSummaryPayload;
  title: string;
  agent: ReturnType<typeof useAgentIdentityView>;
  runtime: SessionRuntimeLabel;
  location?: SessionRowLocation;
  avatarState: AlwaysOnRowSummaryView["avatarState"];
}) {
  const locale = useLocale();

  const scopeLabel =
    location?.project?.name ??
    (session.workspace_id
      ? m.session_sidebar_project({}, { locale })
      : m.session_sidebar_user({}, { locale }));
  const modelText = runtime.model || runtime.label;

  return (
    <HoverCardContent align="start" className="flex w-76 flex-col gap-3 p-4" side="right">
      <div className="flex items-center gap-3">
        <AgentMark
          appearance={agent.appearance}
          label={title}
          provider={runtime.provider}
          quietIdle
          size={40}
          state={avatarState}
          surfaceClassName="ring-popover"
        />
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="truncate text-heading font-medium text-fg-strong">{title}</span>
          <span className="flex items-center gap-1.5 text-small-body text-muted-foreground">
            {runtime.provider ? (
              <KindIcon
                className="size-3.5 shrink-0"
                kind={runtime.provider}
                registry={providerKindIconRegistry}
                size="sm"
              />
            ) : null}
            {modelText ? (
              <>
                <span className="truncate">{modelText}</span>
                <span aria-hidden="true">·</span>
              </>
            ) : null}
            <span className="shrink-0">{scopeLabel}</span>
          </span>
        </div>
      </div>
      <AlwaysOnHoverScheduleMeta summary={summary} />
    </HoverCardContent>
  );
}

export function AlwaysOnRowEndSlot({
  session,
  view,
  actionsVisible,
  rowActions,
}: {
  session: SessionPayload;
  view: AlwaysOnRowSummaryView;
  actionsVisible: boolean;
  rowActions?: ReactNode;
}) {
  const hasActions = actionsVisible && rowActions !== undefined;
  return (
    <span className={cn(SESSION_ROW_END_SLOT_FRAME, "pointer-coarse:flex pointer-coarse:gap-1")}>
      <span
        className={cn(
          "flex items-center gap-1 transition-opacity duration-fast motion-reduce:transition-none",
          hasActions &&
            "group-focus-within/session-row:opacity-0 group-hover/session-row:opacity-0 group-has-data-popup-open/session-row:opacity-0 pointer-coarse:opacity-100!"
        )}
      >
        {view.attentionCount > 0 && !view.archived ? (
          <Pill data-testid={`always-on-attention-${session.id}`} size="xs" tone="attn">
            {view.attentionCount}
          </Pill>
        ) : (
          <Time
            className="text-eyebrow text-subtle tabular-nums"
            iso={session.updated_at}
            mode="compact"
          />
        )}
      </span>
      {hasActions ? (
        <span className="relative z-20 -my-1 flex items-center opacity-0 pointer-coarse:opacity-100 transition-opacity duration-fast group-focus-within/session-row:opacity-100 group-hover/session-row:opacity-100 group-has-data-popup-open/session-row:opacity-100 motion-reduce:transition-none">
          {rowActions}
        </span>
      ) : null}
    </span>
  );
}

export function AlwaysOnRowLocationRow({
  sessionId,
  location,
  computer,
  activity,
}: {
  sessionId: string;
  location?: SessionRowLocation;
  computer?: SessionRowComputerInfo;
  activity?: ReactNode;
}) {
  if (!location && !computer) return null;
  return (
    <span className="col-span-2 col-start-2 grid min-w-0 grid-cols-[minmax(1rem,1fr)_auto] items-center text-eyebrow text-subtle">
      <span className="flex min-w-0 items-center gap-2">
        {location ? (
          <SessionRowLocationLine
            compact={Boolean(activity)}
            location={location}
            sessionId={sessionId}
          />
        ) : null}
        {computer ? (
          <ComputerMetaLabel
            className="max-w-1/2 overflow-hidden text-eyebrow"
            iconKind={computer.iconKind}
            name={computer.name}
            offline={computer.offline}
            platform={computer.platform}
          />
        ) : null}
      </span>
      {activity ? (
        <span className={cn(SESSION_ROW_TRAILING_FRAME, "max-w-none ps-2")}>{activity}</span>
      ) : null}
    </span>
  );
}

export function AlwaysOnRowFooter({
  sessionId,
  view,
  owner,
  modelAccessory,
  hasLocationRow,
  activity,
  trailing,
  canRestore,
  onRestoreAgent,
}: {
  sessionId: string;
  view: AlwaysOnRowSummaryView;
  owner?: ProfileOwner;
  modelAccessory?: ReactNode;
  hasLocationRow: boolean;
  activity?: ReactNode;
  trailing?: ReactNode;
  canRestore: boolean;
  onRestoreAgent?: () => void;
}) {
  const locale = useLocale();

  const showTrailing = (!hasLocationRow && activity) || trailing;
  return (
    <span className="col-span-2 col-start-2 grid min-h-4 min-w-0 grid-cols-[minmax(1rem,1fr)_auto] items-center text-eyebrow whitespace-nowrap text-subtle">
      <span className="flex min-w-0 items-center gap-1.5">
        {owner ? (
          <span className="flex max-w-1/3 min-w-3.5 shrink-0 items-center gap-1.5">
            <ProfileOwnerTag className="shrink-0" compact owner={owner} size="xs" />
            <span aria-hidden="true" className="hidden truncate @[248px]/row:inline">
              {owner.name}
            </span>
          </span>
        ) : null}
        <span
          className={cn("min-w-0 shrink truncate", LINE2_TONE[view.line2Tone])}
          data-slot="always-on-status-line"
          data-testid={`always-on-line2-${sessionId}`}
        >
          {view.line2Text}
        </span>
        {!view.archived ? modelAccessory : null}
      </span>
      {canRestore && onRestoreAgent ? (
        <span className="relative z-20 ms-2 flex shrink-0 items-center">
          <Button
            data-testid={`always-on-restore-${sessionId}`}
            onClick={event => {
              event.stopPropagation();
              onRestoreAgent();
            }}
            size="xs"
            type="button"
            variant="secondary"
          >
            {m.session_sidebar_restore({}, { locale })}
          </Button>
        </span>
      ) : showTrailing ? (
        <span className={cn(SESSION_ROW_TRAILING_FRAME, "max-w-none gap-1.5 ps-2")}>
          {!hasLocationRow ? activity : null}
          {trailing}
        </span>
      ) : null}
    </span>
  );
}
