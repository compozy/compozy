import { useSessionEntryPreload } from "../../hooks/use-session-entry-preload";
import { resolveSessionRowModelView } from "../../lib/session-row-model-view";
import type { AnnotatedGroupSummary } from "../../lib/session-annotated-fold";
import { useSessionRowRuntimeLabel } from "../../hooks/use-session-row-runtime-label";
import { useQueryClient } from "@tanstack/react-query";
import { use } from "react";

import { toast } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useAgentInstanceActions } from "@/systems/agent";

import { SessionListExcludedLabelGroupContext } from "../../contexts/session-list-excluded-label-group-context";
import { SessionLabelGroupsContext } from "../../contexts/session-label-groups-context-value";
import { SessionLabelPickerContext } from "../../contexts/session-label-picker-context-value";
import { alwaysOnInstanceRef, isArchivedAlwaysOnSession } from "../../lib/always-on-session-view";
import { invalidateSessionMutationQueries } from "../../lib/session-query-invalidation";
import { sessionListParentId } from "../../lib/session-hierarchy";
import { isSessionLabelOwner } from "../../lib/session-labels-model";
import { lookupSessionComputer, SessionListComputerContext } from "../../lib/session-list-computer";
import { isSessionListContextRow, SessionListLookContext } from "../../lib/session-list-look";
import { sessionComputerOf, sessionRowKey, withSessionComputer } from "../../lib/session-row-ref";
import { SessionLabelMarks } from "../session-labels/session-label-marks";
import { SessionRowActions } from "../session-row-actions";
import { SessionRowContextMenu } from "../session-row-context-menu";
import { SessionListPinButton } from "./session-list-pin-button";
import { SessionListRowView, type SessionListRowProps } from "./session-list-row-view";
import { SessionSelectionContextItems } from "./session-list-selection-menu";

export type { SessionListRowProps } from "./session-list-row-view";

function isSessionLabelDisplayRoot(session: SessionListRowProps["session"]): boolean {
  if (isSessionLabelOwner(session)) return true;
  return (
    session.listContext === true &&
    (!session.label_root_id || session.label_root_id === session.id) &&
    !sessionListParentId(session)
  );
}

function SessionRowLabelAccessory({
  session,
  resolvedComputer,
  showActions,
  contextRow,
  selectionMode,
  testIdPrefix,
}: {
  session: SessionListRowProps["session"];
  resolvedComputer: ReturnType<typeof sessionComputerOf>;
  showActions: boolean | undefined;
  contextRow: boolean;
  selectionMode: boolean;
  testIdPrefix: string;
}) {
  const computerInfo = use(SessionListComputerContext);
  const openLabelPicker = use(SessionLabelPickerContext);
  const labelGroupsLookup = use(SessionLabelGroupsContext);
  const excludedGroupIds = use(SessionListExcludedLabelGroupContext);
  const assignedLabels = (
    isSessionLabelDisplayRoot(session) ? (session.session_labels ?? []) : []
  ).filter(label => !excludedGroupIds || !label.group_id || !excludedGroupIds.has(label.group_id));
  if (assignedLabels.length === 0) return null;
  const computer = lookupSessionComputer(computerInfo, session.id, resolvedComputer);
  const canEditLabels =
    isSessionLabelOwner(session) &&
    !contextRow &&
    !selectionMode &&
    showActions !== false &&
    computer?.offline !== true &&
    computer?.canOperate !== false &&
    openLabelPicker !== null;
  const labelGroups = labelGroupsLookup?.(resolvedComputer, session.profile_name) ?? [];
  return (
    <SessionLabelMarks
      sessionId={session.id}
      labels={assignedLabels}
      groups={labelGroups}
      editable={canEditLabels}
      onOpenPicker={
        canEditLabels && openLabelPicker
          ? () =>
              openLabelPicker({
                targets: [session],
                computerId: resolvedComputer,
                profileName: session.profile_name,
                anchorElement: () => document.getElementById(`session-label-marks-${session.id}`),
                fallbackAnchorElement: () =>
                  document.querySelector<HTMLElement>(
                    `[data-testid="session-row-actions-${session.id}"]`
                  ),
              })
          : undefined
      }
      testIdPrefix={`${testIdPrefix}-labels`}
    />
  );
}

/**
 * A session list row bound to the live runtime label, the session-entry intent preload and the
 * row menus (`…` actions and right-click, one tree); the presentation is `SessionListRowView`. Linked work
 * and the always-on agent that started a session show inside the session, not on its row (#1191).
 */
export function SessionListRow({
  group,
  ...props
}: SessionListRowProps & { group?: AnnotatedGroupSummary | null }) {
  const {
    session: row,
    computerId,
    current = false,
    selection,
    sessionActions,
    layoutMenu,
    onSelect,
    parentArchived,
  } = props;
  const look = use(SessionListLookContext);
  const resolvedComputer = computerId ?? sessionComputerOf(row);
  const session = withSessionComputer(row, resolvedComputer);
  const remote = isRemoteComputerId(resolvedComputer);
  const queryClient = useQueryClient();
  const instanceActions = useAgentInstanceActions(remote ? resolvedComputer : undefined);
  const archivedAlwaysOn = isArchivedAlwaysOnSession(session);
  const instanceRef = archivedAlwaysOn ? alwaysOnInstanceRef(session) : null;
  const onRestoreAgent =
    props.onRestoreAgent ??
    (instanceRef
      ? () => {
          void instanceActions
            .unarchiveAsync(instanceRef)
            .then(async () => {
              toast.message("Restored agent");
              await invalidateSessionMutationQueries(
                queryClient,
                session.workspace_id ?? "",
                session.id,
                remote ? resolvedComputer : undefined
              );
            })
            .catch(() => undefined);
        }
      : undefined);
  const runtime = useSessionRowRuntimeLabel(session);
  const modelView = group
    ? resolveSessionRowModelView(runtime, props.descendantsEscalation, group)
    : undefined;
  const preloadHandlers = useSessionEntryPreload(session, !current && !selection?.mode);
  const rowKey = sessionRowKey({
    computerId: resolvedComputer,
    sessionId: session.id,
  });
  const selected = selection?.selectedIds.has(rowKey) ?? false;
  // A row inside a multi-selection offers the selection's verbs; one selected row keeps its own.
  const verbs = selected && selection?.verbs && selection.verbs.count > 1 ? selection.verbs : null;
  const contextRow = props.contextRow ?? isSessionListContextRow(row, look);
  const hasAssignedLabels =
    isSessionLabelDisplayRoot(session) && (session.session_labels?.length ?? 0) > 0;
  const modelAccessory =
    props.modelAccessory ??
    (hasAssignedLabels ? (
      <SessionRowLabelAccessory
        session={session}
        resolvedComputer={resolvedComputer}
        showActions={props.showActions}
        contextRow={contextRow}
        selectionMode={Boolean(selection?.mode)}
        testIdPrefix={props.testIdPrefix}
      />
    ) : undefined);
  return (
    <SessionListRowView
      {...props}
      archiveShelf={props.archiveShelf ?? look.archive}
      contextRow={contextRow}
      onRestoreAgent={onRestoreAgent}
      session={session}
      modelAccessory={modelAccessory}
      modelView={modelView}
      preloadHandlers={preloadHandlers}
      rowActions={
        <span className="flex items-center">
          {/* Out of the layout at rest, so the slot keeps the time's width and titles their room. */}
          <span className="hidden pointer-coarse:inline-flex group-focus-within/session-row:inline-flex group-hover/session-row:inline-flex group-has-data-popup-open/session-row:inline-flex">
            <SessionListPinButton session={session} actions={sessionActions} />
          </span>
          <SessionRowActions
            actions={sessionActions}
            layout={layoutMenu}
            onOpen={onSelect}
            parentArchived={parentArchived}
            session={session}
          />
        </span>
      }
      runtime={runtime}
      wrapRow={row => (
        <SessionRowContextMenu
          actions={sessionActions}
          layout={layoutMenu}
          onOpen={onSelect}
          parentArchived={parentArchived}
          render={row}
          selectionMenu={
            verbs ? (
              <SessionSelectionContextItems
                testId={`${props.testIdPrefix}-selection-menu`}
                verbs={verbs}
              />
            ) : undefined
          }
          session={session}
        />
      )}
    />
  );
}
