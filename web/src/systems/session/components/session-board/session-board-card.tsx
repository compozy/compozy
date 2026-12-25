import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { sessionLabelPickerAnchors } from "../../lib/session-label-picker-helpers";
import { memo, use, useContext, type ReactNode } from "react";
import { Checkbox } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { cn } from "@/lib/utils";

import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import { SessionLabelMarks } from "../session-labels/session-label-marks";
import { useSessionCreator } from "../../hooks/use-session-creator";
import { useSessionLeaving } from "../../hooks/use-session-departures";
import { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import { useSessionRowLive } from "../../hooks/use-session-row-live";
import { useSessionHasDraft } from "../../hooks/use-session-store";
import { useSessionBoardCardSelection } from "../../hooks/use-sessions-board-view-selection";
import { isAlwaysOnSession } from "../../lib/always-on-session-view";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { useSessionDisplayTitle } from "../../hooks/use-session-display-title";
import { linkedSessionFacts, summaryMoreLabel } from "../../lib/session-linked-work";
import {
  lookupSessionComputer,
  SessionListComputerContext,
  SessionWritableComputersContext,
} from "../../lib/session-list-computer";
import {
  sessionSectionKey,
  sessionComputerOf,
  sessionRowKeyFor,
  withSessionComputer,
  withoutSessionOccurrence,
} from "../../lib/session-row-ref";
import { SessionRowActions } from "../session-row-actions";
import { SessionRowContextMenu } from "../session-row-context-menu";
import { AlwaysOnCreatorBadge } from "../always-on/always-on-creator-badge";
import { SessionBoardCardView } from "./session-board-card-view";
import { SessionBoardLinkedWorkCount } from "./session-board-linked-work-count";
import { SessionsBoardSelectionMenu } from "./sessions-board-selection-menu";
import { SESSION_BOARD_CARD_CHECKBOX } from "./sessions-board-frame";

export interface SessionBoardCardProps {
  session: SessionBoardPayload;
  /** The computer owning this card; omitted defaults to the session's recorded provenance or local. */
  computerId?: ComputerId;
  /** All projects: the workspace name, shown in the meta row when the card has no PR. */
  workspaceName?: string | null;
  current?: boolean;
  archived?: boolean;
  onOpen: (session: SessionBoardPayload) => void;
  /**
   * The session list's lifecycle verbs: the card then carries a list row's menu,
   * folders included and manual order left out, on right-click (and Shift+F10)
   * and behind its `…` button.
   */
  actions?: SessionLifecycleActionHandlers;
  /** Suppress inline label marks when an outer wrapper (e.g. `SessionBoardLabelCard`) renders them. */
  hideLabelMarks?: boolean;
  /** Render transparent inside an outer unified `bg-card shadow-card` frame (`SessionBoardLabelCard`). */
  embedded?: boolean;
  /** Suppress the footer child-count rollup when an outer card renders its own linked disclosure. */
  hideRollup?: boolean;
  /** Optional status/meta node appended in the card meta row (e.g. live status in label-column mode). */
  metaStatus?: ReactNode;
  /** Spoken label for `metaStatus`, included in the card's accessible name. */
  metaStatusLabel?: string;
  /** Optional extra top-right action rendered beside the `…` trigger (e.g. Move to column for unlabeled cards). */
  trailingAction?: ReactNode;
}

/** The card's hover/focus group: its checkbox and `…` reveal against it. */
const SESSION_BOARD_CARD_FRAME_GROUP = "group/session-card relative w-full min-w-0 shrink-0";

type CardSelection = NonNullable<ReturnType<typeof useSessionBoardCardSelection>>;

function isBoardCardReadOnly(
  computerOffline: boolean,
  effectiveComputerId: ComputerId,
  writable: ReadonlySet<ComputerId> | undefined
) {
  return (
    computerOffline ||
    (isRemoteComputerId(effectiveComputerId) &&
      writable !== undefined &&
      !writable.has(effectiveComputerId))
  );
}

function boardCardOuterClassName({
  useOuterCardFrame,
  current,
  archived,
  selected,
  offline,
}: {
  useOuterCardFrame: boolean;
  current?: boolean;
  archived?: boolean;
  selected?: boolean;
  offline?: boolean;
}) {
  if (!useOuterCardFrame) return undefined;
  return cn(
    "rounded-lg bg-card shadow-card transition-colors duration-base ease-out hover:bg-surface-2",
    current && "bg-selected shadow-inset-strong",
    archived && "bg-transparent shadow-hairline-inset",
    selected && "bg-selected shadow-inset-strong hover:bg-selected",
    offline && "opacity-70"
  );
}

function SessionBoardCardLabelStrip({
  session,
  effectiveComputerId,
  hideLabelMarks,
  readOnly,
  inline = false,
}: {
  session: SessionBoardPayload;
  effectiveComputerId: ComputerId;
  hideLabelMarks?: boolean;
  readOnly: boolean;
  inline?: boolean;
}) {
  const openLabelPicker = use(SessionLabelPickerContext);
  const labelGroupsLookup = use(SessionLabelGroupsContext);
  const rootLabels =
    !hideLabelMarks && isSessionLabelOwner(session) ? (session.session_labels ?? []) : [];
  if (rootLabels.length === 0) return null;
  const labelGroups = labelGroupsLookup?.(effectiveComputerId, session.profile_name) ?? [];
  const onOpenPicker =
    !readOnly && openLabelPicker
      ? (trigger: HTMLButtonElement) =>
          openLabelPicker({
            targets: [session],
            computerId: effectiveComputerId,
            profileName: session.profile_name,
            ...sessionLabelPickerAnchors(trigger, session.id),
          })
      : undefined;
  const marks = (
    <SessionLabelMarks
      computerId={effectiveComputerId}
      sectionKey={sessionSectionKey(session)}
      editable={!readOnly && openLabelPicker !== null}
      groups={labelGroups}
      labels={rootLabels}
      layout="board"
      onOpenPicker={onOpenPicker}
      sessionId={session.id}
      testIdPrefix="board-card-labels"
    />
  );
  if (inline) return marks;
  return (
    <div
      className="flex min-w-0 items-center px-3 pb-2.5"
      data-testid={`session-board-card-labels-${session.id}`}
    >
      {marks}
    </div>
  );
}

const BOARD_CARD_ACTIONS_CLASS =
  "absolute top-2 right-2 z-20 flex items-center gap-0.5 rounded-md bg-surface-2 opacity-0 pointer-coarse:opacity-100 transition-opacity duration-fast group-focus-within/session-card:opacity-100 group-hover/session-card:opacity-100 group-has-data-popup-open/session-card:opacity-100 motion-reduce:transition-none";

/**
 * One session on the board (`_uiux.md` S5), bound to the live runtime label
 * and the session-entry intent preload. The card body is one button that opens
 * the session. With `actions`, the card also takes the session list row's menu:
 * right-click opens it as a context menu, and a `…` button revealed on hover or
 * focus opens it as a dropdown. That button sits beside the open button, never
 * inside it, so choosing a verb never opens the session.
 *
 * Inside the board selection the card selects like a list row: Cmd/Ctrl-click
 * toggles it, Shift-click ranges within its column, and while a selection is
 * open every click toggles. Its checkbox takes the provider mark's place, the
 * `…` gives way as a list row's actions do, and a card inside a selection of
 * several opens the selection's "N sessions" menu instead of its own.
 */
function SessionBoardCardReadOnlyFrame({
  button,
  labelStrip,
  checkbox,
  trailingAction,
  outerCardClass,
}: {
  button: ReactNode;
  labelStrip: ReactNode;
  checkbox: ReactNode;
  trailingAction: ReactNode;
  outerCardClass: string | undefined;
}) {
  if (!checkbox && !labelStrip && !trailingAction) return button;
  return (
    <div className={cn(SESSION_BOARD_CARD_FRAME_GROUP, outerCardClass)}>
      {button}
      {labelStrip}
      {checkbox}
      {trailingAction ? <span className={BOARD_CARD_ACTIONS_CLASS}>{trailingAction}</span> : null}
    </div>
  );
}

function boardCardHasIntegratedLabels(session: SessionBoardPayload, hideLabelMarks?: boolean) {
  return (
    !hideLabelMarks && isSessionLabelOwner(session) && (session.session_labels?.length ?? 0) > 0
  );
}

function SessionBoardCardInteractiveFrame({
  actions,
  session,
  onOpen,
  selection,
  outerCardClass,
  button,
  labelStrip,
  checkbox,
  trailingAction,
}: {
  actions: NonNullable<SessionBoardCardProps["actions"]>;
  session: SessionBoardPayload;
  onOpen: SessionBoardCardProps["onOpen"];
  selection: ReturnType<typeof useSessionBoardCardSelection> | null;
  outerCardClass?: string;
  button: ReactNode;
  labelStrip: ReactNode;
  checkbox: ReactNode;
  trailingAction: ReactNode;
}) {
  const menu = {
    actions,
    session: withoutSessionOccurrence(session),
    readFolders: true,
    onOpen: () => onOpen(session),
  };
  return (
    <SessionRowContextMenu
      {...menu}
      render={
        <div
          className={cn(
            SESSION_BOARD_CARD_FRAME_GROUP,
            outerCardClass,
            !selection?.mode && "pointer-coarse:[&>button:first-child>span:first-child]:pr-7"
          )}
          onContextMenu={selection?.retarget}
        />
      }
      selectionMenu={
        selection?.inMultiSelection ? (
          <SessionsBoardSelectionMenu testId="sessions-board-selection-menu" />
        ) : undefined
      }
    >
      {button}
      {labelStrip}
      {checkbox}
      {selection?.mode ? null : (
        <span
          className={BOARD_CARD_ACTIONS_CLASS}
          data-testid={`session-board-card-actions-${session.id}`}
        >
          {trailingAction}
          <SessionRowActions {...menu} />
        </span>
      )}
    </SessionRowContextMenu>
  );
}

// A catalog read rebuilds its column, and the compiler caches the column's cards as one list. The
// boundary renders only the card whose session changed.
export const SessionBoardCard = memo(function SessionBoardCard({
  actions,
  ...props
}: SessionBoardCardProps) {
  const effectiveComputerId = props.computerId ?? sessionComputerOf(props.session);
  const session = withSessionComputer(props.session, effectiveComputerId);
  const rowKey = sessionRowKeyFor(session, effectiveComputerId);
  const computer = lookupSessionComputer(
    useContext(SessionListComputerContext),
    session.id,
    effectiveComputerId
  );
  const writable = useContext(SessionWritableComputersContext);
  const readOnly = isBoardCardReadOnly(computer?.offline === true, effectiveComputerId, writable);
  const cardSelection = useSessionBoardCardSelection(rowKey);
  const leaving = useSessionLeaving(session);
  if (leaving) return null;
  const selection = readOnly ? null : cardSelection;
  const hasIntegratedLabels = boardCardHasIntegratedLabels(session, props.hideLabelMarks);
  const alwaysOn = isAlwaysOnSession(session);
  const useOuterCardFrame = hasIntegratedLabels && !props.embedded && !alwaysOn;
  const labelStripProps = {
    effectiveComputerId,
    hideLabelMarks: props.hideLabelMarks,
    readOnly,
    session,
  };
  const button = (
    <SessionBoardCardButton
      {...props}
      embedded={props.embedded || useOuterCardFrame}
      labelsSlot={
        alwaysOn && hasIntegratedLabels ? (
          <SessionBoardCardLabelStrip {...labelStripProps} inline />
        ) : undefined
      }
      selection={selection}
      session={session}
    />
  );
  const labelStrip =
    !alwaysOn && hasIntegratedLabels ? <SessionBoardCardLabelStrip {...labelStripProps} /> : null;
  const outerCardClass = boardCardOuterClassName({
    useOuterCardFrame,
    current: props.current,
    archived: props.archived,
    selected: selection?.selected,
    offline: computer?.offline,
  });
  const checkbox = selection ? (
    <SessionBoardCardCheckbox selection={selection} session={session} />
  ) : null;
  if (!actions || readOnly) {
    return (
      <SessionBoardCardReadOnlyFrame
        button={button}
        checkbox={checkbox}
        labelStrip={labelStrip}
        outerCardClass={outerCardClass}
        trailingAction={props.trailingAction}
      />
    );
  }
  return (
    <SessionBoardCardInteractiveFrame
      actions={actions}
      button={button}
      checkbox={checkbox}
      labelStrip={labelStrip}
      onOpen={props.onOpen}
      outerCardClass={outerCardClass}
      selection={selection}
      session={session}
      trailingAction={props.trailingAction}
    />
  );
});

function SessionBoardCardButton({
  selection,
  labelsSlot,
  hideLabelMarks: _hideLabelMarks,
  trailingAction: _trailingAction,
  metaStatus,
  metaStatusLabel,
  ...props
}: Omit<SessionBoardCardProps, "actions"> & {
  selection: CardSelection | null;
  labelsSlot?: ReactNode;
}) {
  const locale = useLocale();

  // A click inside an open selection toggles, so it never warms the session's entry.
  const preloadHandlers = useSessionEntryPreload(props.session, !props.current && !selection?.mode);
  const { runtime, shown } = useSessionRowLive(props.session);
  const { lineage, id } = props.session;
  const hasCreatorCandidate =
    (lineage?.parent_session_id && lineage.parent_session_id !== id) ||
    (lineage?.root_session_id && lineage.root_session_id !== id);
  const effectiveComputer = props.computerId ?? sessionComputerOf(props.session);
  const draft = useSessionHasDraft(props.session.id, effectiveComputer);
  const links = props.session.linked_work;
  const more = links ? summaryMoreLabel(links, locale) : null;
  const metaExtra =
    more || metaStatus ? (
      <>
        {more ? <SessionBoardLinkedWorkCount label={more} /> : null}
        {metaStatus}
      </>
    ) : undefined;
  const linkedMore = [more, metaStatusLabel].filter(Boolean).join(", ") || undefined;
  return (
    <SessionBoardCardView
      {...props}
      labelsSlot={labelsSlot}
      linkedMore={linkedMore}
      metaExtra={metaExtra}
      onOpen={() => props.onOpen(props.session)}
      session={linkedSessionFacts(shown)}
      creatorBadge={
        hasCreatorCandidate ? <SessionBoardCreatorBadge session={props.session} /> : undefined
      }
      {...preloadHandlers}
      onActivate={
        selection
          ? event => {
              if (!selection.activate(event)) props.onOpen(props.session);
            }
          : undefined
      }
      draft={draft}
      runtime={runtime}
      selection={selection ? { selected: selection.selected, mode: selection.mode } : undefined}
    />
  );
}

function SessionBoardCreatorBadge({ session }: { session: SessionBoardPayload }) {
  const creator = useSessionCreator(session);
  return creator ? <AlwaysOnCreatorBadge creator={creator} surface="ring-card" /> : null;
}

/** Revealed on hover or focus, and on every card while a selection is open. */
function SessionBoardCardCheckbox({
  session,
  selection,
}: {
  session: SessionBoardPayload;
  selection: CardSelection;
}) {
  const locale = useLocale();

  const title = useSessionDisplayTitle(session);
  return (
    <Checkbox
      aria-label={m.session_board_select_title({ title }, { locale })}
      checked={selection.selected}
      className={cn(
        SESSION_BOARD_CARD_CHECKBOX,
        "transition-opacity duration-fast motion-reduce:transition-none",
        selection.mode
          ? "opacity-100"
          : "pointer-events-none opacity-0 group-focus-within/session-card:pointer-events-auto group-focus-within/session-card:opacity-100 group-hover/session-card:pointer-events-auto group-hover/session-card:opacity-100"
      )}
      data-testid={`session-board-card-select-${session.id}`}
      onCheckedChange={(_checked, details) => selection.check(details.event)}
    />
  );
}
