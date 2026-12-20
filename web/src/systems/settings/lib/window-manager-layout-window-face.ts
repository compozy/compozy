import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_layout";
import { AppWindow } from "@compozy/ui/icons";

import { getOsAppDescriptor, OS_APP_DESCRIPTORS, type OsAppId } from "@/systems/os";

import type { WindowManagerLayoutWindow } from "./window-manager-layout-types";

export interface LayoutWindowFace {
  title: string;
  detail: string;
  icon: typeof AppWindow;
}

function osAppId(value: string): OsAppId | null {
  return Object.hasOwn(OS_APP_DESCRIPTORS, value) ? (value as OsAppId) : null;
}

/**
 * How a window reads on the canvas. Titles come from the app registry — the same
 * source the shell's window frames use — so a tile is labelled with the words the
 * person already sees on the real window, not with its id.
 */
export function layoutWindowFace(
  window: WindowManagerLayoutWindow | undefined,
  windowId: string,
  locale: Locale = getLocale()
): LayoutWindowFace {
  if (!window) {
    return {
      title: windowId,
      detail: m.settings_layout_not_in_this_workspace({}, { locale }),
      icon: AppWindow,
    };
  }
  const appId = osAppId(window.app);
  const app = appId === null ? null : getOsAppDescriptor(appId);
  return {
    title: app?.title(locale) ?? window.app,
    detail: window.route.pathname,
    icon: app?.icon ?? AppWindow,
  };
}
