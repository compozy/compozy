import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useContext, type ReactNode } from "react";

import { Pin } from "@compozy/ui/icons";
import { Checkbox, Icon, Time, useAbsoluteTime } from "@compozy/ui";

import { cn } from "@/lib/utils";
import { ComputerMetaLabel } from "@/systems/computers/components/computer-chip";
import { ProfileOwnerTag } from "@/systems/profiles/components/profile-owner-tag";
import type { ProfileOwner } from "@/systems/profiles/lib/profile-scope";
import { SessionRowLocationLine } from "./session-list-row-location";

import type { useKeyboardFocusToken } from "../../hooks/use-keyboard-focus-token";
import type { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import type { SessionRowComputerInfo } from "../../lib/session-list-computer";
import { SessionListPinnedSectionContext } from "../../lib/session-list-pinned";
import { sessionWaitingOn } from "../../lib/session-pull-request";
import type { RowMeta } from "../../lib/session-row-meta";
import { sessionRowLocationText, type SessionRowLocation } from "../../lib/session-row-location";
import { hasRunningDescendant, sessionRowTime } from "../../lib/session-running";
import { sessionCheckboxGesture } from "../../lib/session-selection-gesture";
import { sessionIsUnrestricted } from "../../lib/session-unrestricted";
import type { SessionPayload } from "../../types";
import { SessionBadgeMark } from "../session-badge-mark";
import type { SessionDescendantsEscalation } from "../../types";
import { SessionUnrestrictedBadge } from "../session-unrestricted-badge";
import {
  SESSION_ROW_END_SLOT_FRAME,
  SESSION_ROW_DETAILS_FRAME,
  SESSION_ROW_TARGET_FRAME,
  SESSION_ROW_TRAILING_FRAME,
  SESSION_ROW_WHO_FRAME,
} from "./session-list-row-frame";
import { SessionListRowWho } from "./session-list-row-meta";

/** Line 1's title target; its `::after` stretches over the row so the whole row navigates. */
export function SessionRowTarget({
  session,
  title,
  meta,
  groupText,
  location,
  computer,
  emphasized,
  current,
  selected,
  selection,
  badgeMark,
  testId,
  onClick,
  focusHandlers,
  preloadHandlers,
}: {
  session: SessionPayload;
  title: string;
  meta: RowMeta;
  /** A group head's summary line in words. */
  groupText?: string;
  /** The row's location: its full path follows the title in the tooltip and joins the name. */
  location?: SessionRowLocation;
  computer?: SessionRowComputerInfo;
  emphasized: boolean;
  current: boolean;
  selected: boolean;
  selection: SessionRowSelection | undefined;
  /** Line 1's leading status mark. */
  badgeMark: ReactNode;
  testId: string;
  onClick: (event: React.MouseEvent<HTMLElement>) => void;
  focusHandlers: ReturnType<typeof useKeyboardFocusToken>["focusHandlers"];
  preloadHandlers: ReturnType<typeof useSessionEntryPreload>;
}) {
  const locale = useLocale();

  const inPinnedSection = useContext(SessionListPinnedSectionContext);
  const pinnedMark = Boolean(session.pinned_at) && !inPinnedSection;
  const path = location ? sessionRowLocationText(location) : undefined;
  const host = computer?.offline
    ? m.session_sidebar_name_offline({ name: computer.name }, { locale })
    : computer?.name;
  const updated = useAbsoluteTime(sessionRowTime(session), locale);
  return (
    <button
      type="button"
      className={cn(
        SESSION_ROW_TARGET_FRAME,
        "outline-none after:absolute after:inset-0 after:rounded-md",
        emphasized && "font-semibold"
      )}
      data-slot="session-row-target"
      data-sidebar-stop="session"
      data-session-id={session.id}
      title={[title, path, host, updated, meta.reason?.detail].filter(Boolean).join("\n")}
      data-status={session.badge}
      data-testid={testId}
      aria-current={current ? "true" : undefined}
      aria-pressed={selection?.mode ? selected : undefined}
      data-selected={selected || undefined}
      onClick={onClick}
      {...preloadHandlers}
      onFocus={event => {
        focusHandlers.onFocus(event);
        preloadHandlers.onFocus();
      }}
      onBlur={() => {
        focusHandlers.onBlur();
        preloadHandlers.onBlur();
      }}
    >
      {badgeMark}
      {pinnedMark ? (
        <span className="flex min-w-0 items-center gap-1">
          <span className="min-w-0 truncate">{title}</span>
          <Icon as={Pin} size="xs" className="shrink-0 text-faint" aria-hidden="true" />
          <span className="sr-only">{m.session_sidebar_pinned({}, { locale })}</span>
        </span>
      ) : (
        <span className="min-w-0 truncate">{title}</span>
      )}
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
      {groupText ? <span className="sr-only">, {groupText}</span> : null}
      <span className="sr-only">{meta.spoken}</span>
    </button>
  );
}

// Each line sizes its own control. A wide subagent count must not shorten the project path.
const DETAIL_LINE = "grid min-w-0 grid-cols-[minmax(1rem,1fr)_auto] items-center";
const DETAIL_CONTROL = cn(SESSION_ROW_TRAILING_FRAME, "max-w-none ps-2");

/** The row target already names the location, computer and attention state. */
function SessionRowLocationDetails({
  sessionId,
  location,
  computer,
  activity,
  attention,
}: {
  sessionId: string;
  location?: SessionRowLocation;
  computer?: SessionRowComputerInfo;
  activity?: ReactNode;
  attention: ReactNode;
}) {
  if (!location && !computer) return null;
  return (
    <span className={cn(DETAIL_LINE, "col-span-full row-start-1")}>
      <span aria-hidden="true" className="flex min-w-0 items-center gap-2">
        {location ? (
          <SessionRowLocationLine
            location={location}
            sessionId={sessionId}
            compact={Boolean(activity || attention)}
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
        {attention}
      </span>
      {activity ? <span className={DETAIL_CONTROL}>{activity}</span> : null}
    </span>
  );
}

export function SessionRowMetaLine({
  session,
  model,
  nextModel,
  location,
  computer,
  owner,
  meta,
  mark,
  activity,
  trailing,
  modelAccessory,
}: {
  session: SessionPayload;
  model: string;
  nextModel: string;
  location?: SessionRowLocation;
  computer: SessionRowComputerInfo | undefined;
  owner: ProfileOwner | undefined;
  meta: RowMeta;
  mark: ReactNode;
  activity?: ReactNode;
  trailing?: ReactNode;
  modelAccessory?: ReactNode;
}) {
  const hasPlace = Boolean(location || computer);
  const showAttention = meta.shown.length > 0 && !activity && !computer && Boolean(location);
  return (
    <span className={cn(SESSION_ROW_DETAILS_FRAME, DETAIL_LINE)}>
      <SessionRowControls activity={activity} hasPlace={hasPlace} trailing={trailing}>
        <SessionRowLocationDetails
          sessionId={session.id}
          location={location}
          computer={computer}
          activity={activity}
          attention={
            showAttention ? (
              <SessionListRowWho
                model=""
                session={session}
                meta={{ shown: meta.shown, notes: [] }}
              />
            ) : null
          }
        />
      </SessionRowControls>
      <span className="flex min-h-4 min-w-0 items-center gap-1.5 @max-[224px]/row:gap-1">
        <span className={SESSION_ROW_WHO_FRAME}>
          {owner ? (
            <span className="flex min-w-3.5 max-w-1/3 shrink-0 items-center gap-1.5">
              <ProfileOwnerTag compact size="xs" owner={owner} className="shrink-0" />
              <span aria-hidden="true" className="hidden truncate @[248px]/row:inline">
                {owner.name}
              </span>
            </span>
          ) : null}
          {mark}
          <SessionListRowWho
            model={model}
            nextModel={nextModel}
            session={session}
            meta={showAttention ? { shown: [], notes: meta.notes } : meta}
          />
          {modelAccessory}
        </span>
        {sessionIsUnrestricted(session) ? (
          <SessionUnrestrictedBadge
            className="-my-0.5"
            data-testid={`session-row-unrestricted-${session.id}`}
          />
        ) : null}
      </span>
    </span>
  );
}

/** Line 1's end slot: the compact time at rest, the row actions on hover or focus. */
export function SessionRowEndSlot({
  session,
  actions,
}: {
  session: SessionPayload;
  actions: ReactNode;
}) {
  return (
    <span className={cn(SESSION_ROW_END_SLOT_FRAME, "pointer-coarse:flex pointer-coarse:gap-1")}>
      <Time
        iso={sessionRowTime(session)}
        mode="compact"
        className={cn(
          "text-eyebrow text-subtle tabular-nums transition-opacity duration-fast motion-reduce:transition-none",
          actions !== null &&
            "group-focus-within/session-row:opacity-0 group-hover/session-row:opacity-0 group-has-data-popup-open/session-row:opacity-0 pointer-coarse:opacity-100!"
        )}
      />
      {actions !== null ? (
        <span className="relative z-10 -my-1 opacity-0 pointer-coarse:opacity-100 transition-opacity duration-fast group-focus-within/session-row:opacity-100 group-hover/session-row:opacity-100 group-has-data-popup-open/session-row:opacity-100 motion-reduce:transition-none">
          {actions}
        </span>
      ) : null}
    </span>
  );
}

/** Keep the controls together in the DOM. Place the subagent count after the runtime in the grid. */
function SessionRowControls({
  children,
  activity,
  hasPlace,
  trailing,
}: {
  children: ReactNode;
  activity?: ReactNode;
  hasPlace: boolean;
  trailing?: ReactNode;
}) {
  const locale = useLocale();

  const both = Boolean(activity && trailing);
  return (
    <span
      className="contents"
      role={both ? "group" : undefined}
      aria-label={both ? m.session_sidebar_child_sessions_and_subagents({}, { locale }) : undefined}
    >
      {children}
      {trailing || (!hasPlace && activity) ? (
        <span
          className={cn(
            DETAIL_CONTROL,
            "order-last gap-1.5",
            !hasPlace && activity && "@max-[224px]/row:col-span-full @max-[224px]/row:row-start-1"
          )}
        >
          {!hasPlace ? activity : null}
          {trailing}
        </span>
      ) : null}
    </span>
  );
}

/** Line 1's status mark; running work below lifts it (#1926), the row's own subagents by default. */
export function SessionRowBadgeMark({
  session,
  selection,
  descendantsRunning = hasRunningDescendant(session, []),
  descendantsEscalation = null,
}: {
  session: SessionPayload;
  selection: SessionRowSelection | undefined;
  descendantsRunning?: boolean;
  /** A folded annotated branch below needs you or failed (US-018). */
  descendantsEscalation?: SessionDescendantsEscalation | null;
}) {
  return (
    <SessionBadgeMark
      badge={session.badge}
      waitingOn={sessionWaitingOn(session)}
      descendantsRunning={descendantsRunning}
      descendantsEscalation={descendantsEscalation}
      className={cn("size-4", badgeMarkClass(selection))}
    />
  );
}

function badgeMarkClass(selection: SessionRowSelection | undefined): string | undefined {
  if (!selection) return undefined;
  return cn(
    "transition-opacity duration-fast motion-reduce:transition-none group-hover/session-row:opacity-0 group-focus-within/session-row:opacity-0",
    selection.mode && "opacity-0"
  );
}

export function SessionRowCheckbox({
  title,
  sessionId,
  selected,
  selection,
}: {
  title: string;
  sessionId: string;
  selected: boolean;
  selection: SessionRowSelection;
}) {
  const locale = useLocale();

  return (
    <Checkbox
      aria-label={m.session_sidebar_select_title({ title }, { locale })}
      checked={selected}
      className={cn(
        "absolute top-2.5 start-2 z-10 transition-opacity duration-fast motion-reduce:transition-none after:inset-0",
        selection.mode
          ? "opacity-100"
          : "pointer-events-none opacity-0 group-hover/session-row:pointer-events-auto group-hover/session-row:opacity-100 group-focus-within/session-row:pointer-events-auto group-focus-within/session-row:opacity-100"
      )}
      onCheckedChange={(_checked, details) => {
        if (sessionCheckboxGesture(details.event) === "range") selection.toggleRange(sessionId);
        else selection.toggle(sessionId);
      }}
    />
  );
}
