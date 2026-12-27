import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useSyncExternalStore } from "react";
import {
  pendingClarifyCount,
  pendingCredentialCount,
  pendingPermissionCount,
  type SessionPayload,
} from "@/systems/session";

import type { OsWindow } from "../lib/os-types";
import { tabSignal, windowSessionSignal } from "../lib/tab-signal";
import { TAB_MAX_WIDTH, tabPresentation } from "../lib/tab-width";
import {
  ensureWindowSlotStore,
  subscribeWindowSlotRegistry,
  windowSlotSnapshot,
} from "../lib/window-slot-registry";
import { pinnedTabWidth } from "./use-os-tab-bar";
import { useOsWindowTitle } from "./use-os-window-title";
import { useWindowMemberSlot } from "./use-window-member-slot";

const subscribeToNothing = () => () => undefined;
const noSignal = () => null;

/** Interactions waiting on the operator across the tab's session windows. */
function pendingCount(
  members: readonly OsWindow[],
  sessionOf: (win: OsWindow) => SessionPayload | undefined
): number {
  return members.reduce((sum, member) => {
    const session = sessionOf(member);
    return (
      sum +
      (member.app === "session" && session
        ? pendingClarifyCount(session) +
          pendingPermissionCount(session) +
          pendingCredentialCount(session)
        : 0)
    );
  }, 0);
}

export interface OsTabPlateInput {
  members: readonly OsWindow[];
  pinned: boolean;
  active: boolean;
  sessionOf: (win: OsWindow) => SessionPayload | undefined;
  width: number | undefined;
}

/**
 * What one tab plate shows: the lead window's title and crumbs, the label naming the split, the
 * loudest signal and where it sits, the waiting count, and the parts its width keeps.
 */
export function useOsTabPlate({ members, pinned, active, sessionOf, width }: OsTabPlateInput) {
  const locale = useLocale();
  const lead = members[0]!;
  const title = useOsWindowTitle(lead, sessionOf(lead));
  const slot = useWindowMemberSlot(ensureWindowSlotStore(lead.id));
  const crumbs = slot?.crumbs;
  // A single-window tab already observes its own slot. Only splits need the other members.
  const splitSignal = useSyncExternalStore(
    members.length > 1 ? subscribeWindowSlotRegistry : subscribeToNothing,
    members.length > 1
      ? () =>
          tabSignal(
            members.slice(1).map(member => windowSlotSnapshot(member.id)?.tabSignal ?? null)
          )
      : noSignal,
    noSignal
  );
  const signal = tabSignal([
    slot?.tabSignal ?? null,
    splitSignal,
    ...members.map(member => windowSessionSignal(member, sessionOf(member), locale)),
  ]);
  const pending = pendingCount(members, sessionOf);
  const label =
    members.length > 1
      ? m.shell_commands_and_more({ title, detail: members.length - 1 }, { locale })
      : title;
  const plateWidth = pinned ? pinnedTabWidth(members.length) : (width ?? TAB_MAX_WIDTH);
  const show = tabPresentation(plateWidth, active);
  const iconOnly = !pinned && !show.title;
  // The inline signal moves to the tile's corner once the tab is too narrow to show it.
  const cornerSignal = Boolean(signal) && (pinned || !show.signal);
  return { lead, title, crumbs, signal, pending, label, plateWidth, show, iconOnly, cornerSignal };
}
