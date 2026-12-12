import { AuiConfig, AuiProvider } from "@assistant-ui/react";
import { SessionNativeSubagentActivity } from "@/components/assistant-ui/session-native-subagent-activity";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { useSelector, useStore } from "@xstate/store-react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight } from "@compozy/ui/icons";
import { Button, ResizableDrawer, Tooltip, TooltipTrigger, TooltipContent } from "@compozy/ui";
import { useEffect, type ReactNode } from "react";

import {
  SessionChatRuntimeProvider,
  sessionDetailOptions,
  subagentNavigationTarget,
} from "@/systems/session";
import {
  SubagentDrawerContext,
  sessionWindowDrawerLogic,
  type SessionWindowDrawerStore,
  type SubagentNavigation,
  type SubagentView,
  SubagentRuntimeMeta,
  SubagentRowTrail,
  useSessionSubagents,
} from "@/systems/session";
import { SessionThread } from "./session-thread-lazy";

function SubagentTranscript({
  subagent,
  workspaceId,
  navigation,
  embedded,
}: {
  subagent: SubagentView;
  workspaceId: string;
  navigation: SubagentNavigation;
  embedded: boolean;
}) {
  const childId =
    subagent.origin === "provider_native"
      ? subagent.parent_session_id
      : (subagent.child_session_id ?? "");
  const computerId = useCurrentComputerId();
  const query = useQuery(sessionDetailOptions(workspaceId, childId, computerId));
  if (!childId)
    return (
      <p role="status" className="p-4 text-small-body text-muted-foreground">
        {(!embedded && subagent.error) ||
          (subagent.status === "queued" || subagent.status === "running"
            ? "Waiting for the subagent session to start."
            : "No session was created for this subagent.")}
      </p>
    );
  if (query.isError)
    return (
      <div
        role="alert"
        className="flex min-h-0 flex-col items-start gap-2 overflow-y-auto p-4 wrap-anywhere"
      >
        <p>Couldn't load the subagent session.</p>
        <Button variant="ghost" onClick={() => void query.refetch()}>
          Try again
        </Button>
      </div>
    );
  if (!query.data)
    return (
      <p role="status" className="p-4 text-small-body text-muted-foreground">
        Loading session…
      </p>
    );
  const session = query.data;
  if (subagent.origin === "provider_native")
    return (
      <SessionChatRuntimeProvider
        key={childId}
        sessionId={childId}
        workspaceId={workspaceId}
        liveTailEnabled
        readOnly
      >
        <SessionNativeSubagentActivity
          key={subagent.id}
          embedded={embedded}
          subagent={subagent}
          workspaceId={workspaceId}
        />
      </SessionChatRuntimeProvider>
    );
  return (
    <SessionChatRuntimeProvider
      key={childId}
      sessionId={childId}
      workspaceId={workspaceId}
      liveTailEnabled
      readOnly
    >
      <SessionThread
        readOnly
        canPrompt={false}
        liveDataEnabled
        sessionId={childId}
        workspaceId={workspaceId}
        agentName={session.agent_name}
        acpSessionId={session.runtime.acp_session_id}
        sessionState={session.state}
        failure={session.failure}
        subagentNavigation={navigation}
      />
    </SessionChatRuntimeProvider>
  );
}

function SubagentContent({
  subagent,
  workspaceId,
  navigation,
  embedded = false,
}: {
  subagent: SubagentView;
  workspaceId: string;
  navigation: SubagentNavigation;
  embedded?: boolean;
}) {
  return (
    <AuiProvider extends={null} config={AuiConfig({})}>
      <SubagentTranscript
        embedded={embedded}
        navigation={navigation}
        subagent={subagent}
        workspaceId={workspaceId}
      />
    </AuiProvider>
  );
}

/** A new selection requires its own cold-read confirmation before absence closes it. */
function SubagentRemovalGuard({
  subagent,
  workspaceId,
  onClose,
}: {
  subagent: SubagentView;
  workspaceId: string;
  onClose: () => void;
}) {
  const roster = useSessionSubagents(workspaceId, subagent.parent_session_id, {
    confirmOnMount: true,
  });
  const removed = roster.confirmed && !roster.subagents.some(row => row.id === subagent.id);
  useEffect(() => {
    if (removed) onClose();
  }, [removed, onClose]);
  return null;
}

/** The selected parent roster owns live status and admission, including pending child IDs. */
function SubagentDrawerSelection({
  selected,
  navigation,
  children,
  width,
  onWidthChange,
  onClose,
  returnFocus,
}: {
  selected: ReturnType<SessionWindowDrawerStore["getSnapshot"]>["context"]["selected"];
  navigation: SubagentNavigation;
  children: ReactNode;
  width: number;
  onWidthChange: (width: number) => void;
  onClose: () => void;
  returnFocus: HTMLElement | null;
}) {
  const roster = useSessionSubagents(
    selected?.workspaceId ?? "",
    selected?.subagent.parent_session_id ?? "",
    { enabled: selected !== null, computerId: selected?.computerId }
  );
  const subagent = selected
    ? (roster.subagents.find(row => row.id === selected.subagent.id) ?? selected.subagent)
    : null;
  const target =
    selected && subagent
      ? subagentNavigationTarget(subagent, selected.workspaceId, selected.computerId)
      : null;
  return (
    <ResizableDrawer
      open={selected !== null}
      onOpenChange={open => {
        if (!open) onClose();
      }}
      width={width}
      onWidthChange={onWidthChange}
      returnFocus={returnFocus}
      title={
        subagent ? (
          <span className="flex min-w-0 flex-col gap-1">
            <span className="truncate" title={subagent.title}>
              {subagent.title}
            </span>
            <SubagentRuntimeMeta subagent={subagent} />
            <SubagentRowTrail subagent={subagent} glyph />
          </span>
        ) : (
          "Subagent"
        )
      }
      actions={
        target && subagent?.origin !== "provider_native" ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  variant="quiet"
                  size="icon-sm"
                  aria-label="Open as session"
                  onClick={event => {
                    onClose();
                    navigation.openSession(target, { newWindow: event.metaKey || event.ctrlKey });
                  }}
                >
                  <ArrowUpRight />
                </Button>
              }
            />
            <TooltipContent>Open as session</TooltipContent>
          </Tooltip>
        ) : null
      }
      content={
        subagent && selected ? (
          <ComputerScopeContext
            key={`${selected.computerId ?? "local"}:${selected.workspaceId}:${subagent.id}`}
            value={normalizeComputerId(selected.computerId)}
          >
            <SubagentRemovalGuard
              subagent={subagent}
              workspaceId={selected.workspaceId}
              onClose={onClose}
            />
            <SubagentContent
              subagent={subagent}
              workspaceId={selected.workspaceId}
              navigation={navigation}
            />
          </ComputerScopeContext>
        ) : null
      }
    >
      {children}
    </ResizableDrawer>
  );
}

/**
 * The subagent half of the window's one drawer. A session window passes the drawer store it shares
 * with the side chat panel; a drawer mounted alone owns its store.
 */
export function SessionSubagentDrawer({
  children,
  openSession,
  store: sharedStore,
}: {
  children: ReactNode;
  openSession: SubagentNavigation["openSession"];
  store?: SessionWindowDrawerStore;
}) {
  const ownStore = useStore(sessionWindowDrawerLogic);
  const store = sharedStore ?? ownStore;
  const state = useSelector(store, snapshot => snapshot.context);
  const windowComputerId = useCurrentComputerId();
  return (
    <SubagentDrawerContext
      value={{
        store,
        content: (subagent, workspaceId, computerId = windowComputerId) => (
          <div
            className={
              subagent.origin === "provider_native" ? "flex flex-col" : "flex h-96 flex-col"
            }
          >
            <ComputerScopeContext value={computerId}>
              <SubagentContent
                subagent={subagent}
                workspaceId={workspaceId}
                navigation={{ openSession }}
                embedded
              />
            </ComputerScopeContext>
          </div>
        ),
        open: (subagent, options, workspaceId, computerId = windowComputerId) => {
          const target = subagentNavigationTarget(subagent, workspaceId, computerId);
          if (options.newWindow && subagent.origin !== "provider_native") {
            if (target) {
              store.trigger.closed();
              openSession(target, options);
            }
            return;
          }
          store.trigger.opened({
            subagent,
            workspaceId,
            ...(isRemoteComputerId(computerId) ? { computerId } : {}),
            trigger: document.activeElement instanceof HTMLElement ? document.activeElement : null,
          });
        },
      }}
    >
      <SubagentDrawerSelection
        selected={state.selected}
        width={state.width}
        returnFocus={state.returnFocus}
        onWidthChange={width => store.trigger.resized({ width })}
        onClose={() => store.trigger.closed()}
        navigation={{ openSession }}
      >
        {children}
      </SubagentDrawerSelection>
    </SubagentDrawerContext>
  );
}
