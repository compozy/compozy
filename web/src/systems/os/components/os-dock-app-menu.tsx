import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuShortcut,
  ContextMenuTrigger,
} from "@compozy/ui";
import type * as React from "react";

import { useDesktop } from "../hooks/use-desktop";
import { useOsShell } from "../hooks/use-os-shell";
import { openContextMenuFromKeyboard } from "../lib/context-menu-keyboard";
import type { LaunchPlacement } from "../lib/launch-placement";
import { hasWindowForApp, mruWindowInstance } from "../lib/window-instance-lookup";
import type { OsAppId } from "../lib/os-types";

export interface OsDockAppMenuProps {
  appId: OsAppId;
  /** Opens a new instance at the chosen destination (the dock owns per-app launch rules). */
  onLaunch: (placement: LaunchPlacement) => void;
  children: React.ReactNode;
}

/**
 * The launch-surface destination chooser (ADR-005, shell-rail P6): plain
 * activation stays focus-first, while the right-click menu makes every
 * destination an explicit new instance. The modifier hints teach the click
 * grammar the rail also accepts (⌥ split, ⇧ new desktop).
 */
export function OsDockAppMenu({ appId, onLaunch, children }: OsDockAppMenuProps) {
  const locale = useLocale();
  const { manager, coordinator } = useOsShell();
  const hasInstance = useDesktop(state => hasWindowForApp(state.windows, appId));

  const goToTab = () => {
    const state = manager.getState();
    const target = mruWindowInstance(state.windows, state.client?.focusOrder ?? [], {
      app: appId,
    });
    if (target !== null) void coordinator.userActivateWindow(target.id);
  };
  const item = (placement: LaunchPlacement) => ({
    "data-testid": `os-dock-app-menu-${appId}-${placement}`,
    onClick: () => onLaunch(placement),
  });

  return (
    <ContextMenu>
      <ContextMenuTrigger
        render={
          <div className="contents" onKeyDown={openContextMenuFromKeyboard}>
            {children}
          </div>
        }
      />
      <ContextMenuContent data-testid={`os-dock-app-menu-${appId}`}>
        <ContextMenuItem {...item("tab")}>
          {m.shell_open_in_new_tab({}, { locale })}
        </ContextMenuItem>
        <ContextMenuItem {...item("split")}>
          {m.shell_open_in_split({}, { locale })}
          <ContextMenuShortcut>{m.shell_click({}, { locale })}</ContextMenuShortcut>
        </ContextMenuItem>
        <ContextMenuItem {...item("desktop")}>
          {m.shell_open_in_new_desktop({}, { locale })}
          <ContextMenuShortcut>{m.shell_click_2({}, { locale })}</ContextMenuShortcut>
        </ContextMenuItem>
        {hasInstance ? (
          <>
            <ContextMenuSeparator />
            <ContextMenuItem data-testid={`os-dock-app-menu-${appId}-go-to-tab`} onClick={goToTab}>
              {m.shell_go_to_tab({}, { locale })}
            </ContextMenuItem>
          </>
        ) : null}
      </ContextMenuContent>
    </ContextMenu>
  );
}
