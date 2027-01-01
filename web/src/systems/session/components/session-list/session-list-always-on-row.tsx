import type { SessionInstanceSummaryPayload } from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Pin } from "@compozy/ui/icons";
import { useContext, type ReactNode } from "react";

import { HoverCard, HoverCardTrigger, Icon, cn, useAbsoluteTime } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import type { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import type { ProfileOwner } from "@/systems/profiles/lib/profile-scope";

import type { useKeyboardFocusToken } from "../../hooks/use-keyboard-focus-token";
import type { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { alwaysOnRowSummary, type AlwaysOnRowSummaryView } from "../../lib/always-on-session-view";
import type { SessionRowComputerInfo } from "../../lib/session-list-computer";
import { SessionListPinnedSectionContext } from "../../lib/session-list-pinned";
import { sessionRowLocationText, type SessionRowLocation } from "../../lib/session-row-location";
import type { SessionPayload, SessionRuntimeLabel } from "../../types";
import {
  AlwaysOnRowEndSlot,
  AlwaysOnRowFooter,
  AlwaysOnRowHoverDetails,
  AlwaysOnRowLocationRow,
} from "./session-list-always-on-row-parts";
import { SessionRowCheckbox } from "./session-list-row-parts";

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

function AlwaysOnRowAvatarCell({
  sessionId,
  title,
  agent,
  runtime,
  avatarState,
  hasLocationRow,
  highlighted,
  selection,
}: {
  sessionId: string;
  title: string;
  agent: ReturnType<typeof useAgentIdentityView>;
  runtime: SessionRuntimeLabel;
  avatarState: AlwaysOnRowSummaryView["avatarState"];
  hasLocationRow: boolean;
  highlighted: boolean;
  selection?: SessionRowSelection;
}) {
  return (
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
      data-testid={`always-on-avatar-cell-${sessionId}`}
    >
      <AgentMark
        appearance={agent.appearance}
        label={title}
        provider={runtime.provider}
        quietIdle
        size={24}
        state={avatarState}
        surfaceClassName={highlighted ? "ring-selected" : "ring-sunken"}
      />
    </span>
  );
}

function AlwaysOnRowTargetButton({
  session,
  summary,
  title,
  agent,
  runtime,
  location,
  view,
  current,
  selected,
  selection,
  showPinMark,
  path,
  host,
  testIdPrefix,
  onActivate,
  focusHandlers,
  preloadHandlers,
}: {
  session: SessionPayload;
  summary: SessionInstanceSummaryPayload;
  title: string;
  agent: ReturnType<typeof useAgentIdentityView>;
  runtime: SessionRuntimeLabel;
  location?: SessionRowLocation;
  view: AlwaysOnRowSummaryView;
  current: boolean;
  selected: boolean;
  selection?: SessionRowSelection;
  showPinMark: boolean;
  path?: string;
  host?: string;
  testIdPrefix: string;
  onActivate: (event: React.MouseEvent<HTMLElement>) => void;
  focusHandlers: ReturnType<typeof useKeyboardFocusToken>["focusHandlers"];
  preloadHandlers: ReturnType<typeof useSessionEntryPreload>;
}) {
  const locale = useLocale();

  const emphasized = !view.archived && (view.avatarState === "needs-you" || current);
  const updated = useAbsoluteTime(session.updated_at, locale);
  const tooltip = [title, path, host, updated, view.line2Text].filter(Boolean).join("\n");

  return (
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
            title={tooltip}
            type="button"
          />
        }
      >
        <span className="min-w-0 truncate">{title}</span>
        {showPinMark ? (
          <>
            <Icon aria-hidden="true" as={Pin} className="shrink-0 text-faint" size="xs" />
            <span className="sr-only">{m.session_sidebar_pinned({}, { locale })}</span>
          </>
        ) : null}
        {path ? (
          <span className="sr-only">
            {m.session_sidebar_in({}, { locale })} {path}
          </span>
        ) : null}
        {host ? (
          <span className="sr-only">
            {m.session_sidebar_on({}, { locale })} {host}
          </span>
        ) : null}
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
  const locale = useLocale();

  const inPinnedSection = useContext(SessionListPinnedSectionContext);
  const view = alwaysOnRowSummary(session, summary, undefined, locale);
  const showPinMark = Boolean(session.pinned_at) && !inPinnedSection && !view.archived;
  const hasLocationRow = Boolean(location || computer);
  const path = location ? sessionRowLocationText(location) : undefined;
  const host = computer?.offline
    ? m.session_sidebar_name_offline({ name: computer.name }, { locale })
    : computer?.name;

  return (
    <>
      <AlwaysOnRowAvatarCell
        agent={agent}
        avatarState={view.avatarState}
        hasLocationRow={hasLocationRow}
        highlighted={current || selected}
        runtime={runtime}
        selection={selection}
        sessionId={session.id}
        title={title}
      />

      <AlwaysOnRowTargetButton
        agent={agent}
        current={current}
        focusHandlers={focusHandlers}
        host={host}
        location={location}
        onActivate={onActivate}
        path={path}
        preloadHandlers={preloadHandlers}
        runtime={runtime}
        selected={selected}
        selection={selection}
        session={session}
        showPinMark={showPinMark}
        summary={summary}
        testIdPrefix={testIdPrefix}
        title={title}
        view={view}
      />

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
