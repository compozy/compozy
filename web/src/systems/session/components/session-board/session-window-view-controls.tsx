import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { Button, Eyebrow, Popover, PopoverContent, PopoverTrigger } from "@compozy/ui";
import { ChevronDown } from "@compozy/ui/icons";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import {
  ComputerScopePicker,
  computerScopeName,
  useComputers,
  type ComputerScopeCount,
} from "@/systems/computers";

import { useSessionWindowComputerControls } from "../../hooks/use-session-window-computer-controls";
import type { SessionWindowViewMode } from "../../lib/session-sidebar-scope";
import { SESSION_VIEW_ICONS, sessionViewLabel } from "../../lib/session-view-modes";
import { SessionViewToggle } from "./session-view-toggle";

export interface SessionWindowViewControlsProps {
  windowScopeId: string;
  value: SessionWindowViewMode;
  onValueChange: (next: SessionWindowViewMode) => void;
  /** Optional handler to open Settings → Computers from the scope picker footer. */
  onManageComputers?: () => void;
  /**
   * Fold the controls into one "Session view" menu that names the view and a narrowed
   * computer scope. The default shows the List | Kanban | Map toggle and the scope picker inline.
   */
  compact?: boolean | "icon";
  /** Inline beside a scope picker, the toggle shows its icons without words. */
  viewIconsOnly?: boolean;
}

/**
 * Shared Sessions window view controls: List | Kanban | Map toggle plus the per-window
 * computer scope picker (`F8`). Every Sessions window site mounts this one control so
 * they stay identical; the picker hides when no remote computer is enabled (`N6`)
 * without firing workspace or profile reads.
 */
export function SessionWindowViewControls({
  windowScopeId,
  compact = false,
  ...props
}: SessionWindowViewControlsProps) {
  const { canRead, enabledComputers } = useComputers({ passive: true });
  if (!canRead || enabledComputers.length === 0) {
    return (
      <SessionViewControlsFrame compact={compact} scopeName={null} value={props.value}>
        {close => (
          <SessionViewToggle
            onValueChange={next => {
              props.onValueChange(next);
              close();
            }}
            value={props.value}
          />
        )}
      </SessionViewControlsFrame>
    );
  }
  // The topbar renders this slot outside the publishing window's context.
  return (
    <WindowScopeContext value={windowScopeId}>
      <SessionWindowMultiComputerControls compact={compact} {...props} />
    </WindowScopeContext>
  );
}

function SessionWindowMultiComputerControls({
  value,
  onValueChange,
  onManageComputers,
  compact,
  viewIconsOnly = false,
}: Omit<SessionWindowViewControlsProps, "windowScopeId">) {
  const locale = useLocale();

  const { computerSources, handleReconnect, reconnectingIds, scopeState, upgradeSheet } =
    useSessionWindowComputerControls();
  const remote = computerSources.hasRemoteComputers;
  const countsByComputer = new Map<string, ComputerScopeCount>(
    computerSources.sources.map(source => [
      source.key,
      { count: source.count, needsYou: source.needsYou },
    ])
  );
  const scopeName =
    remote && scopeState.scope !== "all"
      ? computerScopeName(scopeState.scope, computerSources.remoteComputers, locale)
      : null;

  return (
    <SessionViewControlsFrame compact={compact ?? false} scopeName={scopeName} value={value}>
      {close => (
        <>
          <SessionViewToggle
            iconsOnly={viewIconsOnly && remote && !compact}
            onValueChange={next => {
              onValueChange(next);
              close();
            }}
            value={value}
          />
          {remote ? (
            <ComputerScopePicker
              computers={computerSources.remoteComputers}
              countsByComputer={countsByComputer}
              local={computerSources.local}
              onChange={next => {
                scopeState.setScope(next);
                close();
              }}
              onManageComputers={onManageComputers}
              onReconnect={handleReconnect}
              onUpgrade={upgradeSheet ? () => upgradeSheet.openUpgradeSheet() : undefined}
              reconnectingIds={reconnectingIds}
              value={scopeState.scope}
            />
          ) : null}
        </>
      )}
    </SessionViewControlsFrame>
  );
}

/**
 * Inline: the controls share one row, toggle first and scope picker at the far end.
 * Compact: one quiet menu button names the current view and narrowed scope; the
 * menu holds the same controls and closes after a choice.
 */
function SessionViewControlsFrame({
  compact,
  value,
  scopeName,
  children,
}: {
  compact: boolean | "icon";
  value: SessionWindowViewMode;
  /** The narrowed computer scope, or `null` while every computer shows. */
  scopeName: string | null;
  children: (close: () => void) => ReactNode;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  if (!compact) {
    return (
      <div
        className="flex min-w-0 flex-1 items-center justify-between gap-2"
        data-testid="session-view-controls"
      >
        {children(() => undefined)}
      </div>
    );
  }
  const label = sessionViewLabel(value, locale);
  const iconOnly = compact === "icon";
  const ViewIcon = SESSION_VIEW_ICONS[value];
  return (
    <Popover onOpenChange={setOpen} open={open}>
      <PopoverTrigger
        render={
          <Button
            aria-label={m.session_board_session_view_label_detail1(
              { label, detail1: scopeName !== null ? ` · ${scopeName}` : "" },
              { locale }
            )}
            className="min-w-0 gap-1.5"
            data-testid="session-view-controls-trigger"
            size={iconOnly ? "icon-sm" : "sm"}
            type="button"
            variant="quiet"
          />
        }
      >
        <ViewIcon
          aria-hidden="true"
          className={iconOnly && scopeName !== null ? "text-brand-strong" : undefined}
        />
        {!iconOnly && (
          <>
            {label}
            {scopeName !== null ? (
              <span className="max-w-32 truncate text-muted-foreground">· {scopeName}</span>
            ) : null}
            <ChevronDown aria-hidden="true" className="size-3" />
          </>
        )}
      </PopoverTrigger>
      <PopoverContent
        align="start"
        aria-label={m.session_board_session_view({}, { locale })}
        className="flex w-auto flex-col items-start gap-3 p-3"
        data-testid="session-view-controls-menu"
      >
        <Eyebrow>{m.session_board_session_view({}, { locale })}</Eyebrow>
        {children(() => setOpen(false))}
      </PopoverContent>
    </Popover>
  );
}
