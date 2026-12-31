import { useSessionLaterDetails } from "../../hooks/use-session-later-details";
import { useLocale } from "@compozy/i18n/react";
import { sessionSelectionGesture } from "../../lib/session-selection-gesture";
import { useContext, type HTMLAttributes, type ReactElement, type ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { cn } from "@/lib/utils";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import type { ProfileOwner } from "@/systems/profiles/lib/profile-scope";

import { useKeyboardFocusToken } from "../../hooks/use-keyboard-focus-token";
import type { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionDragHandlers, SessionRowDropEdge } from "../../hooks/use-session-list-dnd";
import type { SessionDescendantsEscalation, SessionRuntimeLabel } from "../../types";
import { useQuotaWaitClock } from "../../hooks/use-quota-wait-clock";
import type { SessionRowSelection } from "../../hooks/use-session-selection";
import { sessionBadgeSignal } from "../../lib/session-badge";
import { useSessionDisplayTitle } from "../../hooks/use-session-display-title";
import { useSessionRowPlace } from "../../hooks/use-session-row-place";
import { isAlwaysOnSession, isArchivedAlwaysOnSession } from "../../lib/always-on-session-view";
import { annotatedGroupSummary } from "../../lib/session-annotated-fold";
import {
  resolveSessionRowModelView,
  type SessionRowModelView,
} from "../../lib/session-row-model-view";
import {
  lookupSessionComputer,
  SessionListComputerContext,
  type SessionRowComputerInfo,
} from "../../lib/session-list-computer";
import type { SessionRowLayoutMenu } from "../../lib/session-menu-tree";
import { sessionWaitingOn } from "../../lib/session-pull-request";
import { sessionWaitsForQuota } from "../../lib/session-quota-wait";
import { rowMeta } from "../../lib/session-row-meta";
import { SessionListRowOccurrenceContext } from "../../contexts/session-list-row-occurrence-context-value";
import { sessionListOccurrenceRowKey } from "../../lib/session-list-label-occurrence";
import { sessionComputerOf, withSessionComputer } from "../../lib/session-row-ref";
import type { SessionPayload } from "../../types";
import { SessionLaterDetails } from "../session-later-details";
import { SessionListAgentMark } from "./session-list-agent-mark";
import { SessionListAlwaysOnRowBody } from "./session-list-always-on-row";
import { SessionListProviderMark } from "./session-list-provider-mark";
import { SessionRowDragFrame } from "./session-list-row-drag-frame";
import {
  SESSION_ROW_ALWAYS_ON_FRAME,
  SESSION_ROW_FRAME,
  SESSION_ROW_LATER_FRAME,
  SESSION_ROW_MARK_TOOLTIP_DELAY,
} from "./session-list-row-frame";
import {
  SessionRowBadgeMark,
  SessionRowCheckbox,
  SessionRowEndSlot,
  SessionRowMetaLine,
  SessionRowTarget,
} from "./session-list-row-parts";

export interface SessionListRowProps {
  session: SessionPayload;
  /** The computer owning this row; omitted defaults to the session's recorded provenance or local. */
  computerId?: ComputerId;
  /**
   * The row's profile, supplied only while the aggregate is on and only where it
   * adds information: a scoped list already answers "whose work is this", and a
   * child in its root's profile repeats it (US-011.AC-1).
   */
  owner?: ProfileOwner;
  /** A child in its root's project repeats nothing: the project badge is omitted. */
  inheritsProject?: boolean;
  /** The row's listed parent is archived: an archived subagent session waits for it. */
  parentArchived?: boolean;
  current?: boolean;
  onSelect: () => void;
  sessionActions: SessionLifecycleActionHandlers;
  showActions?: boolean;
  testIdPrefix: string;
  /** A subagent session whose ancestry was deleted: it leads its thread, labelled. */
  orphanedSubagent?: boolean;
  /**
   * The row sits in the Archived list: "Archived" would repeat on every row, so only a row that is
   * not archived says so.
   */
  archiveShelf?: boolean;
  /** The row sits on the Later shelf, so it carries no Later note. */
  laterShelf?: boolean;
  /**
   * The row is only context: a parent outside the list's filter or shelf that holds rows inside it.
   * It reads quieter than the rows it holds.
   */
  contextRow?: boolean;
  /** Child sessions share the location line. Subagents share the runtime line. */
  activity?: ReactNode;
  trailing?: ReactNode;
  selection?: SessionRowSelection;
  /** Folder moves and manual-order verbs for a root row in the workspace list. */
  layoutMenu?: SessionRowLayoutMenu;
  /** Drag source/target wiring for a root row in the workspace list. */
  drag?: SessionDragHandlers;
  /** The pending drop lands on this edge of the row. */
  dropEdge?: SessionRowDropEdge | null;
  /** This row is the one being dragged. */
  dragging?: boolean;
  /** A child session or subagent below runs; defaults to the row's own live subagents (#1926). */
  descendantsRunning?: boolean;
  /** A folded annotated branch below needs you or failed: the leading mark escalates (US-018). */
  descendantsEscalation?: SessionDescendantsEscalation | null;
  /** Optional control in the space left after the identity and runtime text (e.g. labels or parent link). */
  modelAccessory?: ReactNode;
  /** Inline Restore handler for archived always-on agents on the Archive shelf. */
  onRestoreAgent?: () => void;
}

export interface SessionListRowViewProps extends SessionListRowProps {
  /** A group head's summary line in words, for the row's accessible name. */
  groupText?: string;
  /** The live runtime label the provider mark and meta line read. */
  runtime: SessionRuntimeLabel;
  /** Session-entry intent preload on the row target. */
  preloadHandlers: ReturnType<typeof useSessionEntryPreload>;
  /** Pre-resolved model labels and escalation from the container's live panel badge read. */
  modelView?: SessionRowModelView;
  /** The row actions (`…` menu), revealed in line 1's end slot on hover or focus. */
  rowActions?: ReactNode;
  /** Wraps the row in its right-click menu. */
  wrapRow?: (row: ReactElement<HTMLAttributes<HTMLElement>>) => ReactNode;
}

function activateSessionRow(
  event: React.MouseEvent<HTMLElement>,
  sessionId: string,
  selection: SessionRowSelection | undefined,
  onSelect: () => void
) {
  const gesture = selection ? sessionSelectionGesture(event, selection.mode) : "open";
  if (gesture === "range") selection?.toggleRange(sessionId);
  else if (gesture === "toggle") selection?.toggle(sessionId);
  else onSelect();
}

function rowDataComputerId(
  computer: SessionRowComputerInfo | undefined,
  effectiveComputerId: ComputerId | undefined
): string | undefined {
  if (computer?.id) return computer.id;
  if (effectiveComputerId && effectiveComputerId !== "local") return effectiveComputerId;
  return undefined;
}

/** The meta line's agent face and provider mark. Both navigate like the row. */
function SessionRowMarks({
  session,
  agent,
  runtime,
  keyboardFocus,
  onActivate,
}: {
  session: SessionPayload;
  agent: ReturnType<typeof useAgentIdentityView>;
  runtime: SessionRuntimeLabel;
  keyboardFocus: number | null;
  onActivate: (event: React.MouseEvent<HTMLElement>) => void;
}) {
  return (
    <>
      {session.agent_name ? (
        <span className="flex min-w-4 shrink-[1000] items-center">
          <SessionListAgentMark
            appearance={agent.appearance}
            label={agent.label}
            onClick={onActivate}
            sessionId={session.id}
          />
          <span
            aria-hidden="true"
            data-slot="session-agent-name"
            className="hidden truncate ps-1.5 @[313px]/row:inline group-has-[[data-compact-agent]]/session-row:invisible group-has-[[data-compact-agent]]/session-row:absolute"
          >
            {agent.label}
          </span>
        </span>
      ) : null}
      <SessionListProviderMark
        sessionId={session.id}
        runtime={runtime}
        delay={SESSION_ROW_MARK_TOOLTIP_DELAY}
        keyboardFocus={keyboardFocus}
        onClick={onActivate}
      />
    </>
  );
}

/** The title target covers the row. Branch controls, selection and menus stay independent. */
export function SessionListRowView(props: SessionListRowViewProps) {
  const { session, wrapRow } = props;
  const effectiveComputerId = props.computerId ?? sessionComputerOf(session);
  // A Multiple label section gives its copy of the row its own selection key.
  const rowKey = sessionListOccurrenceRowKey(
    session,
    effectiveComputerId,
    useContext(SessionListRowOccurrenceContext)
  );
  const computer = lookupSessionComputer(
    useContext(SessionListComputerContext),
    session.id,
    effectiveComputerId
  );
  const frame = sessionRowFrame(props, rowKey, computer);
  const row = (
    <SessionRowDragFrame
      className={frame.className}
      data-computer-id={rowDataComputerId(computer, effectiveComputerId)}
      data-computer-offline={frame.offline ? "true" : undefined}
      data-slot="session-list-row"
      drag={frame.canAct ? props.drag : undefined}
      dropEdge={props.dropEdge ?? null}
      dragging={props.dragging ?? false}
      dropTestId={`${props.testIdPrefix}-drop-${props.dropEdge}-${session.id}`}
      onContextMenu={frame.onContextMenu}
    >
      <SessionListRowBody
        {...props}
        session={withSessionComputer(session, effectiveComputerId)}
        computer={computer}
        rowKey={rowKey}
        selected={frame.selected}
        selection={frame.canAct ? props.selection : undefined}
        showActions={frame.canAct}
      />
    </SessionRowDragFrame>
  );
  if (!frame.canAct || !wrapRow) return row;
  return wrapRow(row);
}

/** What the row frame reads: selection, whether the row can act, and its look. */
function sessionRowFrame(
  props: SessionListRowViewProps,
  rowKey: string,
  computer: SessionRowComputerInfo | undefined
) {
  const { selection, showActions = true } = props;
  const selected = selection?.selectedIds.has(rowKey) ?? false;
  const offline = computer?.offline === true;
  const canAct = showActions && !offline && computer?.canOperate !== false;
  const alwaysOn = isAlwaysOnSession(props.session);
  // On the active list an archived agent is a search result, and its words say it is archived.
  const archivedAgent = props.archiveShelf === true && isArchivedAlwaysOnSession(props.session);
  return {
    selected,
    offline,
    canAct,
    className: cn(
      alwaysOn ? SESSION_ROW_ALWAYS_ON_FRAME : SESSION_ROW_FRAME,
      "[content-visibility:auto] [contain-intrinsic-block-size:auto_44px]",
      "group/session-row transition-colors hover:bg-surface-2 has-[[data-slot=session-row-target]:focus-visible]:shadow-focus-inset",
      (selected || props.current) && "bg-selected hover:bg-selected",
      (offline || props.contextRow || archivedAgent) && "opacity-70"
    ),
    onContextMenu: () => {
      if (canAct && selection?.mode && !selected) selection.selectOnly(rowKey);
    },
  };
}

interface SessionListRowBodyProps extends SessionListRowViewProps {
  rowKey: string;
  selected: boolean;
  computer: SessionRowComputerInfo | undefined;
}

function SessionListRowBody({
  session,
  rowKey,
  selected,
  computer,
  owner,
  inheritsProject = false,
  current = false,
  onSelect,
  showActions = true,
  testIdPrefix,
  activity,
  trailing,
  selection,
  orphanedSubagent = false,
  archiveShelf = false,
  laterShelf = false,
  contextRow = false,
  runtime,
  modelView: containerModelView,
  groupText,
  modelAccessory,
  preloadHandlers,
  rowActions,
  descendantsRunning,
  descendantsEscalation,
  onRestoreAgent,
}: SessionListRowBodyProps) {
  const locale = useLocale();

  const title = useSessionDisplayTitle(session);
  const signal = sessionBadgeSignal(session.badge, sessionWaitingOn(session), locale);
  const group = annotatedGroupSummary(session, undefined, locale);
  const modelView =
    containerModelView ?? resolveSessionRowModelView(runtime, descendantsEscalation, group);
  const { keyboardFocus, focusHandlers } = useKeyboardFocusToken();
  const actionsVisible = showActions && !selection?.mode;
  const agent = useAgentIdentityView(session.agent_name, {
    computerId: session.computerId,
    workspace: session.workspace_id,
    profile: session.profile_name,
  });
  const location = useSessionRowPlace(session, inheritsProject);
  const activate = (event: React.MouseEvent<HTMLElement>) =>
    activateSessionRow(event, rowKey, selection, onSelect);
  const details = useSessionLaterDetails(session);
  const now = useQuotaWaitClock(sessionWaitsForQuota(session));
  if (isAlwaysOnSession(session)) {
    return (
      <SessionListAlwaysOnRowBody
        actionsVisible={actionsVisible}
        activity={activity}
        agent={agent}
        canAct={showActions}
        computer={computer}
        current={current}
        focusHandlers={focusHandlers}
        location={location}
        modelAccessory={modelAccessory}
        onActivate={activate}
        onRestoreAgent={onRestoreAgent}
        owner={owner}
        preloadHandlers={preloadHandlers}
        rowActions={rowActions}
        rowKey={rowKey}
        runtime={runtime}
        selected={selected}
        selection={selection}
        session={session}
        summary={session.instance_summary}
        testIdPrefix={testIdPrefix}
        title={title}
        trailing={trailing}
      />
    );
  }
  const meta = rowMeta(
    {
      details,
      session,
      agentLabel: session.agent_name ? agent.label : "",
      runtime,
      signal,
      orphanedSubagent,
      archiveShelf,
      laterShelf,
      now,
    },
    locale
  );
  return (
    <>
      <SessionRowTarget
        session={session}
        title={title}
        meta={meta}
        groupText={groupText ?? group?.text}
        location={location}
        computer={computer}
        emphasized={signal.attention === "needs-you" || current}
        current={current}
        selected={selected}
        selection={selection}
        badgeMark={
          <SessionRowBadgeMark
            session={session}
            selection={selection}
            descendantsRunning={descendantsRunning}
            descendantsEscalation={modelView.escalation}
          />
        }
        testId={`${testIdPrefix}-session-${session.id}`}
        onClick={activate}
        focusHandlers={focusHandlers}
        preloadHandlers={preloadHandlers}
      />
      {selection ? (
        <SessionRowCheckbox
          title={title}
          sessionId={rowKey}
          selected={selected}
          selection={selection}
        />
      ) : null}
      <SessionRowEndSlot session={session} actions={actionsVisible ? (rowActions ?? null) : null} />
      <SessionRowMetaLine
        location={location}
        activity={activity}
        session={session}
        // A context row is there for what it holds: its model would push its note out.
        model={contextRow ? "" : modelView.model}
        nextModel={contextRow ? "" : modelView.nextModel}
        computer={computer}
        owner={owner}
        meta={meta}
        mark={
          <SessionRowMarks
            agent={agent}
            keyboardFocus={keyboardFocus}
            onActivate={activate}
            runtime={runtime}
            session={session}
          />
        }
        trailing={trailing}
        modelAccessory={modelAccessory}
      />
      <SessionLaterDetails className={SESSION_ROW_LATER_FRAME} session={session} />
    </>
  );
}
