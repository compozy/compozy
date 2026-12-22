import { sessionTitleNamesAgent, type SessionAgentLabelOf } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_apps";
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

/** The title of a session's Browser, the same before and after its window mounts. */
export function browserOfSessionTitle(
  session: SessionPayload,
  agentLabelOf: SessionAgentLabelOf | undefined,
  locale: Locale
): string {
  const name = getSessionDisplayTitle(session, agentLabelOf, locale);
  return m.shell_apps_browser_of_session({ name }, { locale });
}

/** A window's title: the one its session gives, the surface's live label, else the app's name. */
export function osWindowTitle(
  win: OsWindow,
  session: SessionPayload | undefined,
  slot: TopbarSlotValue | null,
  agentLabelOf: SessionAgentLabelOf | undefined,
  locale: Locale
): string {
  if (win.app === "session" && session)
    return getSessionDisplayTitle(session, agentLabelOf, locale);
  if (win.app === "browser" && session) return browserOfSessionTitle(session, agentLabelOf, locale);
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
      enabled: session !== undefined && sessionTitleNamesAgent(session),
    }),
    locale
  );
}
