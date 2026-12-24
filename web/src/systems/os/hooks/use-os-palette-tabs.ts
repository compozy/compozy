import type { SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import { shallowEqual } from "@xstate/store";
import { useEffect, useSyncExternalStore } from "react";

import { useSessionAgentLabelOf, type SessionPayload } from "@/systems/session";

import { osAppId } from "../lib/app-catalog";
import { isNeedsYouSession } from "../lib/attention-model";
import type { OsDesktopRuntimeStore } from "../lib/os-types";
import { windowSessionLookup } from "../lib/window-session";
import {
  pruneWindowSlotStores,
  subscribeWindowSlotRegistry,
  windowSlotRegistryVersion,
  windowSlotSnapshot,
} from "../lib/window-slot-registry";
import { useDesktop } from "./use-desktop";
import type { OsPaletteTabResult } from "./use-os-palette-entities";
import { osWindowTitle } from "./use-os-window-title";

const noopWindowSlotSubscribe = () => () => undefined;
const closedWindowSlotVersion = () => 0;

/** Reads live tab metadata only while visible; reopening observes the current stores. */
export function usePaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[]
) {
  const locale = useLocale();

  // A closed palette has no tab rows. Do not wake its entity/query tree for
  // geometry publications; opening reads the current projection immediately.
  const desktopData = useDesktop(
    state => (open ? { desktops: state.desktops, windows: state.windows } : null),
    shallowEqual
  );
  useSyncExternalStore(
    open ? subscribeWindowSlotRegistry : noopWindowSlotSubscribe,
    open ? windowSlotRegistryVersion : closedWindowSlotVersion,
    open ? windowSlotRegistryVersion : closedWindowSlotVersion
  );
  const liveWindowIds = Object.keys(desktopData?.windows ?? {}).join("\0");
  useEffect(() => {
    if (open) pruneWindowSlotStores(new Set(liveWindowIds.split("\0")));
  }, [open, liveWindowIds]);

  const agentLabelOf = useSessionAgentLabelOf({ enabled: open });
  const slots =
    desktopData !== null
      ? new Map(Object.values(desktopData.windows).map(win => [win.id, windowSlotSnapshot(win.id)]))
      : new Map<string, ReturnType<typeof windowSlotSnapshot>>();
  return desktopData === null
    ? []
    : projectPaletteTabs(
        open,
        destinationWindowId,
        sessions,
        desktopData,
        slots,
        agentLabelOf,
        locale
      );
}

function projectPaletteTabs(
  open: boolean,
  destinationWindowId: string | null,
  sessions: readonly SessionPayload[],
  desktopData: Pick<OsDesktopRuntimeStore, "desktops" | "windows">,
  slots: ReadonlyMap<string, ReturnType<typeof windowSlotSnapshot>>,
  agentLabelOf: SessionAgentLabelOf,
  locale: Locale
): OsPaletteTabResult[] {
  const tabs: OsPaletteTabResult[] = [];
  if (open) {
    const desktopNames = new Map(desktopData.desktops.map(desktop => [desktop.id, desktop.name]));
    const sessionOf = windowSessionLookup(new Map(sessions.map(session => [session.id, session])));
    for (const win of Object.values(desktopData.windows)) {
      const app = osAppId(win.app);
      if (app === null) continue;
      if (app === "new-tab" && win.id === destinationWindowId) continue;
      const session = sessionOf(win);
      tabs.push({
        windowId: win.id,
        app,
        label: osWindowTitle(win, session, slots.get(win.id) ?? null, agentLabelOf, locale),
        desktopName: desktopNames.get(win.desktopId) ?? "",
        needsInput:
          app === "session" && session !== undefined && isNeedsYouSession(session, locale),
      });
    }
    tabs.sort((left, right) => left.label.localeCompare(right.label));
  }

  return tabs;
}
