import { sessionTitleNamesAgent, type SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import type { TopbarSlotValue } from "@compozy/ui";

import {
  getSessionDisplayTitle,
  useSessionAgentLabelOf,
  type SessionPayload,
} from "@/systems/session";

import { getOsAppDescriptor } from "../lib/app-catalog";
import type { OsWindow } from "../lib/os-types";
import { ensureWindowSlotStore } from "../lib/window-slot-registry";
import { useWindowMemberSlot } from "./use-window-member-slot";

/** A window's title: a session's display title, the surface's live label, else the app's name. */
export function osWindowTitle(
  win: OsWindow,
  session: SessionPayload | undefined,
  slot: TopbarSlotValue | null,
  agentLabelOf: SessionAgentLabelOf | undefined,
  locale: Locale
): string {
  if (win.app === "session" && session)
    return getSessionDisplayTitle(session, agentLabelOf, locale);
  const label = slot?.tabLabel ?? slot?.crumb;
  return typeof label === "string" && label.trim() !== ""
    ? label
    : getOsAppDescriptor(win.app).title(locale);
}

/** `osWindowTitle` kept live against the slot its window's surface publishes. */
export function useOsWindowTitle(win: OsWindow, session: SessionPayload | undefined): string {
  const locale = useLocale();
  const slot = useWindowMemberSlot(ensureWindowSlotStore(win.id));
  return osWindowTitle(
    win,
    session,
    slot,
    useSessionAgentLabelOf({
      workspace: session?.workspace_id,
      profile: session?.profile_name,
      enabled: win.app === "session" && session !== undefined && sessionTitleNamesAgent(session),
    }),
    locale
  );
}
