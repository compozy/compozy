import { Pin } from "@compozy/ui/icons";
import { useContext, type ReactNode } from "react";

import {
  Button,
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
  Icon,
  KindIcon,
  Pill,
  Time,
  cn,
  formatAbsoluteTime,
  providerKindIconRegistry,
} from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import type { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { formatRelativeClock } from "@/systems/agent";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";
import type { ProfileOwner } from "@/systems/profiles/lib/profile-scope";

import type { useKeyboardFocusToken } from "../../hooks/use-keyboard-focus-token";
import type { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import {
  alwaysOnRowSummary,
  formatNextCheckLabel,
  type AlwaysOnLineTone,
  type AlwaysOnRowSummaryView,
  type SessionInstanceSummaryPayload,
} from "../../lib/always-on-session-view";
import type { SessionRowComputerInfo } from "../../lib/session-list-computer";
import { SessionListPinnedSectionContext } from "../../lib/session-list-pinned";
import { sessionRowLocationText, type SessionRowLocation } from "../../lib/session-row-location";
import type { SessionPayload, SessionRuntimeLabel } from "../../types";
import { SESSION_ROW_END_SLOT_FRAME, SESSION_ROW_TRAILING_FRAME } from "./session-list-row-frame";
import { SessionRowLocationLine } from "./session-list-row-location";
import { SessionRowCheckbox } from "./session-list-row-parts";

const LINE2_TONE: Record<AlwaysOnLineTone, string> = {
  accent: "text-brand-strong",
  warning: "text-warning",
  danger: "text-destructive",
  subtle: "text-subtle",
};

export interface SessionListAlwaysOnRowBodyProps {
  session: SessionPayload;
  summary: SessionInstanceSummaryPayload;
  rowKey: string;
  title: string;
  agent: ReturnType<typeof useAgentIdentityView>;
  runtime: SessionRuntimeLabel;
  location?: SessionRowLocation;
  computer?: SessionRowComputerInfo;
  owner?: ProfileOwner;
  current: boolean;
  selected: boolean;
  selection?: SessionRowSelection;
  actionsVisible: boolean;
  canAct: boolean;
  rowActions?: ReactNode;
  modelAccessory?: ReactNode;
  activity?: ReactNode;
  trailing?: ReactNode;
  testIdPrefix: string;
  onActivate: (event: React.MouseEvent<HTMLElement>) => void;
  onRestoreAgent?: () => void;
  focusHandlers: ReturnType<typeof useKeyboardFocusToken>["focusHandlers"];
  preloadHandlers: ReturnType<typeof useSessionEntryPreload>;
}

function formatHoverCheckLine(summary: SessionInstanceSummaryPayload): string {
  const lastCheck = formatRelativeClock(summary.last_check_at);
  const nextCheck = summary.state === "paused" ? null : formatNextCheckLabel(summary.next_wake_at);
  return [lastCheck ? `Last check ${lastCheck}` : null, nextCheck].filter(Boolean).join(" · ");
}

function AlwaysOnHoverScheduleMeta({ summary }: { summary: SessionInstanceSummaryPayload }) {
  const checkLine = formatHoverCheckLine(summary);
  const watches = summary.active_schedules_count;
  if (!checkLine && watches <= 0) return null;
  return (
    <div className="flex flex-col gap-1 border-t border-line-soft pt-2.5 text-eyebrow text-subtle">
      {checkLine ? <span>{checkLine}</span> : null}
      {watches > 0 ? (
        <span>
          {watches} {watches === 1 ? "active watch" : "active watches"}
        </span>
      ) : null}
    </div>
  );
}

function AlwaysOnRowHoverDetails({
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
  const scopeLabel = location?.project?.name ?? (session.workspace_id ? "Project" : "User");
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

function AlwaysOnRowEndSlot({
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

function AlwaysOnRowLocationRow({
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

function AlwaysOnRowFooter({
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
            Restore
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

/**
 * Unified always-on main session row (`_uiux.md` S1, `US-001` AC-1.2):
 * - 24px `AgentMark` vertically centered across all 2 or 3 row lines (`row-span-2` / `row-span-3`)
 * - Line 1 end slot: compact time or attention pill swapping on hover/focus to Pin + `…`
 * - Meta line: live/next-check summary (no raw provider/model at rest) + sibling `SessionLabelMarks`
 * - Archive shelf: muted/read-only row with inline `Restore` button
 * - Zero nested `<button>` elements
 */
export function SessionListAlwaysOnRowBody({
  session,
  summary,
  rowKey,
  title,
  agent,
  runtime,
  location,
  computer,
  owner,
  current,
  selected,
  selection,
  actionsVisible,
  canAct,
  rowActions,
  modelAccessory,
  activity,
  trailing,
  testIdPrefix,
  onActivate,
  onRestoreAgent,
  focusHandlers,
  preloadHandlers,
}: SessionListAlwaysOnRowBodyProps) {
  const inPinnedSection = useContext(SessionListPinnedSectionContext);
  const view = alwaysOnRowSummary(session, summary);
  const emphasized = !view.archived && (view.avatarState === "needs-you" || current);
  const showPinMark = Boolean(session.pinned_at) && !inPinnedSection && !view.archived;
  const hasLocationRow = Boolean(location || computer);
  const path = location ? sessionRowLocationText(location) : undefined;
  const host = computer?.offline ? `${computer.name} (Offline)` : computer?.name;

  return (
    <>
      <span
        aria-hidden="true"
        className={cn(
          "pointer-events-none col-start-1 flex items-center justify-center self-center",
          hasLocationRow ? "row-span-3" : "row-span-2",
          selection &&
            "transition-opacity duration-fast motion-reduce:transition-none group-hover/session-row:opacity-0 group-focus-within/session-row:opacity-0",
          selection?.mode && "opacity-0"
        )}
        data-slot="always-on-avatar-cell"
        data-testid={`always-on-avatar-cell-${session.id}`}
      >
        <AgentMark
          appearance={agent.appearance}
          label={title}
          provider={runtime.provider}
          quietIdle
          size={24}
          state={view.avatarState}
          surfaceClassName={current || selected ? "ring-selected" : "ring-sunken"}
        />
      </span>

      <HoverCard>
        <HoverCardTrigger
          render={
            <button
              aria-current={current ? "true" : undefined}
              aria-pressed={selection?.mode ? selected : undefined}
              className={cn(
                "col-start-2 row-start-1 flex min-w-0 cursor-pointer items-center gap-1.5 text-left text-item-title leading-5 font-medium text-fg outline-none after:absolute after:inset-0 after:rounded-md",
                emphasized && "font-semibold"
              )}
              data-always-on-row={session.agent_name}
              data-selected={selected || undefined}
              data-session-id={session.id}
              data-sidebar-stop="session"
              data-slot="session-row-target"
              data-status={session.badge}
              data-testid={`${testIdPrefix}-session-${session.id}`}
              {...preloadHandlers}
              onBlur={() => {
                focusHandlers.onBlur();
                preloadHandlers.onBlur();
              }}
              onClick={onActivate}
              onFocus={event => {
                focusHandlers.onFocus(event);
                preloadHandlers.onFocus();
              }}
              title={[path, host, formatAbsoluteTime(session.updated_at), view.line2Text]
                .filter(Boolean)
                .join("\n")}
              type="button"
            />
          }
        >
          <span className="min-w-0 truncate">{title}</span>
          {showPinMark ? (
            <>
              <Icon aria-hidden="true" as={Pin} className="shrink-0 text-faint" size="xs" />
              <span className="sr-only">, pinned</span>
            </>
          ) : null}
          {path ? <span className="sr-only">, in {path}</span> : null}
          {host ? <span className="sr-only">, on {host}</span> : null}
          <span className="sr-only">, {view.line2Text}</span>
        </HoverCardTrigger>
        <AlwaysOnRowHoverDetails
          agent={agent}
          avatarState={view.avatarState}
          location={location}
          runtime={runtime}
          session={session}
          summary={summary}
          title={title}
        />
      </HoverCard>

      {selection ? (
        <SessionRowCheckbox
          selected={selected}
          selection={selection}
          sessionId={rowKey}
          title={title}
        />
      ) : null}

      <AlwaysOnRowEndSlot
        actionsVisible={actionsVisible}
        rowActions={rowActions}
        session={session}
        view={view}
      />

      <AlwaysOnRowLocationRow
        activity={activity}
        computer={computer}
        location={location}
        sessionId={session.id}
      />

      <AlwaysOnRowFooter
        activity={activity}
        canRestore={view.archived && canAct}
        hasLocationRow={hasLocationRow}
        modelAccessory={modelAccessory}
        onRestoreAgent={onRestoreAgent}
        owner={owner}
        sessionId={session.id}
        trailing={trailing}
        view={view}
      />
    </>
  );
}
