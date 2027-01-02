import { SubagentSeenAction } from "@/systems/session/components/subagents/subagent-seen-action";
import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { useSelector, useStore } from "@xstate/store-react";
import { ArrowUpRight } from "@compozy/ui/icons";
import { Button, ResizableDrawer, Tooltip, TooltipTrigger, TooltipContent } from "@compozy/ui";
import { useEffect, type ReactNode } from "react";

import {
  SubagentDrawerContext,
  sessionWindowDrawerLogic,
  subagentNavigationTarget,
  type SessionWindowDrawerStore,
  type SubagentNavigation,
  type SubagentView,
  SubagentRuntimeMeta,
  SubagentRowTrail,
  useSessionSubagents,
  useSubagentTarget,
} from "@/systems/session";
import { useComputers } from "@/systems/computers";
import { SubagentContent } from "./session-subagent-transcript";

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
  const locale = useLocale();
  const roster = useSessionSubagents(
    selected?.workspaceId ?? "",
    selected?.subagent.parent_session_id ?? "",
    { enabled: selected !== null, computerId: selected?.computerId }
  );
  const subagent = selected
    ? (roster.subagents.find(row => row.id === selected.subagent.id) ?? selected.subagent)
    : null;
  const targetOf = useSubagentTarget(normalizeComputerId(selected?.computerId));
  const target = selected && subagent ? targetOf(subagent, selected.workspaceId) : null;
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
          m.shell_apps_subagent({}, { locale })
        )
      }
      actions={
        target && subagent?.origin !== "provider_native" ? (
          <>
            {subagent ? (
              <SubagentSeenAction subagent={subagent} computerId={selected?.computerId} />
            ) : null}
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    variant="quiet"
                    size="icon-sm"
                    aria-label={m.shell_apps_open_as_session({}, { locale })}
                    onClick={event => {
                      onClose();
                      navigation.openSession(target, { newWindow: event.metaKey || event.ctrlKey });
                    }}
                  >
                    <ArrowUpRight />
                  </Button>
                }
              />
              <TooltipContent>{m.shell_apps_open_as_session({}, { locale })}</TooltipContent>
            </Tooltip>
          </>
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
              // The question of a child on another computer is not in the lists of this one.
              decisions={subagent.computer != null}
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
  const registry = useComputers({ passive: true });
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
          const target = subagentNavigationTarget(subagent, workspaceId, computerId, registry);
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
